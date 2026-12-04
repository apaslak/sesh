package rex

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/joshmedeski/sesh/v2/execwrap"
	"github.com/joshmedeski/sesh/v2/home"
	"github.com/joshmedeski/sesh/v2/oswrap"
	"github.com/joshmedeski/sesh/v2/sessiontree"
	"github.com/joshmedeski/sesh/v2/shell"
	"github.com/stretchr/testify/require"
)

// isolatedAppShell replaces only the GUI's session selection; all server operations are real.
type isolatedAppShell struct {
	shell.Shell
	selected string
}

func (s *isolatedAppShell) CmdCapture(binary string, args ...string) (string, error) {
	if len(args) >= 7 && args[2] == "-C" && args[3] == "client:test-app" &&
		args[4] == "do" && args[5] == "session.select" {
		s.selected = strings.TrimPrefix(args[6], "session_id=")
		return "", nil
	}
	return s.Shell.CmdCapture(binary, append([]string{"--autostart=false"}, args...)...)
}

// TestNavigationIsolated exercises real picker-pane teardown without touching a running Rex app.
func TestNavigationIsolated(t *testing.T) {
	if os.Getenv("SESH_REX_ISOLATED_TEST") != "1" {
		t.Skip("set SESH_REX_ISOLATED_TEST=1 to launch a disposable local Rex server")
	}
	binary, err := exec.LookPath("rex")
	require.NoError(t, err)
	root, err := os.MkdirTemp("", "rh-") // Short path: macOS Unix socket paths are limited.
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(root) })
	endpoint := "unix://" + filepath.Join(root, "s")
	var logs bytes.Buffer
	server := exec.Command(binary, "server", "run", "--listen", endpoint, "--config", "/dev/null",
		"--state-dir", root, "--restore=false")
	server.Stdout, server.Stderr = &logs, &logs
	require.NoError(t, server.Start())
	t.Cleanup(func() {
		_ = server.Process.Signal(os.Interrupt)
		done := make(chan error, 1)
		go func() { done <- server.Wait() }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			_ = server.Process.Kill()
			<-done
		}
		if t.Failed() {
			t.Log(logs.String())
		}
	})
	require.Eventually(t, func() bool {
		return exec.Command(binary, "-S", endpoint, "--autostart=false", "--timeout", "500ms",
			"api", "call", "server.status", "{}").Run() == nil
	}, 10*time.Second, 20*time.Millisecond)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("SHELL", "/bin/sh")
	sh := &isolatedAppShell{Shell: shell.NewShell(execwrap.NewExec(), home.NewHome(oswrap.NewOs()))}
	backend := NewBackend(sh, binary, endpoint, "client:test-app")
	panes := map[string]historyPane{}
	for _, label := range []string{"zp6", "sesh", "notes", "review"} {
		data, err := sh.CmdCapture(binary, "-S", endpoint, "new", label, "--json", "--shell=none", "--", "/bin/sh")
		require.NoError(t, err)
		var created struct {
			Session string `json:"session_id"`
			Windows []struct {
				ID     string   `json:"window_id"`
				Blocks []string `json:"block_ids"`
			} `json:"initial_windows"`
		}
		require.NoError(t, json.Unmarshal([]byte(data), &created))
		require.Len(t, created.Windows, 1)
		require.Len(t, created.Windows[0].Blocks, 1)
		panes[label] = historyPane{Session: created.Session, Window: created.Windows[0].ID, Block: created.Windows[0].Blocks[0]}
	}
	navigation := func(label string) *Navigation {
		t.Helper()
		n, err := NewNavigation(backend, panes[label].Block)
		require.NoError(t, err)
		return n
	}
	openPicker := func() (string, string) {
		t.Helper()
		origin := panes["sesh"]
		args, err := json.Marshal(struct {
			Session string      `json:"session_id"`
			Window  string      `json:"window_id"`
			Focus   bool        `json:"focus"`
			Bounds  [4]float64  `json:"bounds"`
			Layout  shellLayout `json:"layout"`
		}{Session: origin.Session, Window: origin.Window, Focus: true,
			Bounds: [4]float64{.18, .25, .64, .5},
			Layout: shellLayout{Block: shellBlock{Flavor: "com.superlogical.terminal.shell",
				Label: "sesh-picker:" + origin.Block, Options: shellOptions{Command: []string{"/bin/sh"}}}}})
		require.NoError(t, err)
		data, err := backend.rawCall("session.new_layer", string(args))
		require.NoError(t, err)
		var created struct {
			Layer string `json:"layer_id"`
		}
		require.NoError(t, json.Unmarshal(data, &created))
		data, err = backend.call("session.view", request{Session: origin.Session})
		require.NoError(t, err)
		view, err := decodeView(data, origin.Session)
		require.NoError(t, err)
		for _, window := range view.Windows {
			if window.ID == origin.Window {
				require.NotEqual(t, origin.Block, window.Focused)
				return created.Layer, window.Focused
			}
		}
		t.Fatal("picker window missing")
		return "", ""
	}
	closePicker := func(layer string) {
		t.Helper()
		data, err := json.Marshal(struct {
			Session string `json:"session_id"`
			Layer   string `json:"layer_id"`
		}{Session: panes["sesh"].Session, Layer: layer})
		require.NoError(t, err)
		_, err = backend.rawCall("session.close_layer", string(data))
		require.NoError(t, err)
	}

	require.NoError(t, navigation("sesh").Focus(sessiontree.SessionTarget{Session: panes["notes"].Session}))
	require.NoError(t, navigation("notes").Previous())
	require.Equal(t, panes["sesh"].Session, sh.selected)
	layer, picker := openPicker()
	review := panes["review"]
	require.NoError(t, navigation("sesh").FocusFromPicker(
		sessiontree.PaneTarget{Session: review.Session, Window: review.Window, Pane: review.Block}, picker))
	closePicker(layer)
	require.NoError(t, navigation("review").Previous())
	require.Equal(t, panes["sesh"].Session, sh.selected)
	require.NoError(t, navigation("sesh").Previous())
	require.Equal(t, review.Session, sh.selected)
	require.NoError(t, navigation("review").Previous())

	layer, _ = openPicker()
	require.NoError(t, backend.FinishPicker(panes["sesh"].Block, false, nil))
	closePicker(layer)
	require.NoError(t, navigation("sesh").Previous())
	require.Equal(t, review.Session, sh.selected, "cancelling a real popup preserves explicit history")

	path := t.TempDir()
	require.NoError(t, navigation("review").ConnectDirectory(path))
	directorySession := sh.selected
	require.NotEqual(t, review.Session, directorySession)
	snapshot, err := backend.Snapshot()
	require.NoError(t, err)
	require.Len(t, snapshot.Sessions, 5, "directory connection creates only one session")
	var directoryPane string
	for _, session := range snapshot.Sessions {
		if session.ID == directorySession {
			require.NotEmpty(t, session.Windows)
			require.NotEmpty(t, session.Windows[0].Panes)
			directoryPane = session.Windows[0].Panes[0].ID
		}
	}
	require.NotEmpty(t, directoryPane)
	fromDirectory, err := NewNavigation(backend, directoryPane)
	require.NoError(t, err)
	require.NoError(t, fromDirectory.Previous())
	require.Equal(t, review.Session, sh.selected)
	require.NoError(t, navigation("review").Focus(sessiontree.SessionTarget{Session: panes["sesh"].Session}))
	// Reusing the directory still goes through tracked navigation.
	require.NoError(t, navigation("sesh").ConnectDirectory(path))
	require.Equal(t, directorySession, sh.selected)
	snapshot, err = backend.Snapshot()
	require.NoError(t, err)
	require.Len(t, snapshot.Sessions, 5)
	store, err := newHistoryStore(snapshot.Server, "client:test-app")
	require.NoError(t, err)
	entry, err := store.load()
	require.NoError(t, err)
	require.Equal(t, panes["sesh"], entry.Previous)

	// Directory errors also restore the picker instead of hiding its error.
	fromDirectory, err = NewNavigation(backend, directoryPane)
	require.NoError(t, err)
	require.NoError(t, fromDirectory.Previous())
	layer, picker = openPicker()
	require.Error(t, navigation("sesh").ConnectDirectoryFromPicker(filepath.Join(root, "missing-directory"), picker))
	require.Equal(t, panes["sesh"].Session, sh.selected)
	require.NoError(t, backend.FinishPicker(panes["sesh"].Block, false, nil))
	closePicker(layer)
}
