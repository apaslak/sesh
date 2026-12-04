package rex

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/joshmedeski/sesh/v2/sessiontree"
	"github.com/joshmedeski/sesh/v2/shell"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// navigationFixture replaces the external Rex boundary, retaining real navigation and disk history.
type navigationFixture struct {
	t         *testing.T
	sh        *shell.MockShell
	current   string
	fail      bool
	paneFail  bool
	inventory string
	server    string
	onSelect  func()
	focused   map[string]string
}

func newNavigationFixture(t *testing.T) *navigationFixture {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	f := &navigationFixture{t: t, sh: shell.NewMockShell(t), current: "sesh", server: "run-1",
		focused: map[string]string{"sesh": "block:sesh", "notes": "block:notes", "review": "block:review"}}
	f.sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "server.status", "{}").
		RunAndReturn(func(string, ...string) (string, error) {
			return `{"instance_id":"` + f.server + `"}`, nil
		})
	for _, name := range []string{"sesh", "notes", "review", "picker"} {
		session := name
		if name == "picker" {
			session = "sesh"
		}
		placement := `{"session_id":"session:` + session + `","block":{"block_id":"block:` + name +
			`","window_id":"window:` + session + `","label":"` + name + `"}}`
		f.sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "block", "inspect", "-s", "block:"+name, "block:"+name, "--json").
			Return(placement, nil).Maybe()
	}
	inventory := `{"status":{"instance_id":"run-1"},"list":{"sessions":[]},
		"views":{},"processes":{}}`
	var data struct {
		Status    map[string]string              `json:"status"`
		List      map[string][]map[string]string `json:"list"`
		Views     map[string]json.RawMessage     `json:"views"`
		Processes map[string]json.RawMessage     `json:"processes"`
	}
	require.NoError(t, json.Unmarshal([]byte(inventory), &data))
	for _, name := range []string{"sesh", "notes", "review"} {
		data.List["sessions"] = append(data.List["sessions"], map[string]string{"session_id": "session:" + name, "label": name})
		data.Views["session:"+name] = json.RawMessage(`{"revision":1,"session_id":"session:` + name +
			`","active_window_id":"window:` + name + `","windows":[{"window_id":"window:` + name +
			`","focused_block_id":"block:` + name + `","layers":[{"blocks":[{"block_id":"block:` + name +
			`","creator_name":"com.superlogical.terminal"}]}]}]}`)
	}
	encoded, err := json.Marshal(data)
	require.NoError(t, err)
	f.inventory = string(encoded)
	f.sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "do", "--all", "-e", mock.Anything).
		RunAndReturn(func(string, ...string) (string, error) { return f.inventory, nil }).Maybe()
	for _, name := range []string{"sesh", "notes", "review"} {
		f.sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "-C", "client:origin", "do", "session.select", "session_id=session:"+name).
			RunAndReturn(f.selectSession).Maybe()
		f.sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "-C", "client:origin", "do", "session.select",
			"session_id=session:"+name, "window_id=window:"+name).RunAndReturn(f.selectSession).Maybe()
		f.sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "session.focus_block",
			`{"session_id":"session:`+name+`","block_id":"block:`+name+`"}`).RunAndReturn(func(string, ...string) (string, error) {
			if f.paneFail {
				return "", errors.New("pane disappeared")
			}
			f.focused[name] = "block:" + name
			return `{"revision":2}`, nil
		}).Maybe()
	}
	return f
}

func (f *navigationFixture) selectSession(_ string, args ...string) (string, error) {
	if f.fail {
		return "", errors.New("selection refused")
	}
	f.current = strings.TrimPrefix(args[6], "session_id=session:")
	if f.onSelect != nil {
		f.onSelect()
	}
	return "", nil
}

func (f *navigationFixture) navigation() *Navigation {
	f.t.Helper()
	n, err := NewNavigation(NewBackend(f.sh, "rex-test", testServer, "client:origin"), "block:"+f.current)
	require.NoError(f.t, err)
	return n
}

func TestNavigationPreviousIgnoresPickerAndTogglesExactPanes(t *testing.T) {
	f := newNavigationFixture(t)
	require.NoError(t, f.navigation().Focus(sessiontree.SessionTarget{Session: "session:notes"}))
	require.Equal(t, "notes", f.current)
	require.NoError(t, f.navigation().Previous())
	require.Equal(t, "sesh", f.current)
	require.NoError(t, f.navigation().FocusFromPicker(
		sessiontree.PaneTarget{Session: "session:review", Window: "window:review", Pane: "block:review"}, "block:picker"))
	require.Equal(t, "review", f.current)
	f.focused["sesh"] = "block:other"
	for _, want := range []string{"sesh", "review", "sesh", "review"} {
		require.NoError(t, f.navigation().Previous())
		require.Equal(t, want, f.current)
		require.Equal(t, "block:"+want, f.focused[want], "restore the exact originating pane, not the session's new focus")
	}
}

func TestNavigationSameSessionAndCancelledPickerPreservePrevious(t *testing.T) {
	f := newNavigationFixture(t)
	require.NoError(t, f.navigation().Focus(sessiontree.SessionTarget{Session: "session:notes"}))
	require.NoError(t, f.navigation().Focus(sessiontree.PaneTarget{Session: "session:notes", Window: "window:notes", Pane: "block:notes"}))
	// Opening/cancelling the picker never calls a Navigation selection method.
	_ = f.navigation()
	require.NoError(t, f.navigation().Previous())
	require.Equal(t, "sesh", f.current)
}

func TestNavigationMissingHistoryDoesNotGuess(t *testing.T) {
	f := newNavigationFixture(t)
	require.ErrorContains(t, f.navigation().Previous(), "previous")
	require.Equal(t, "sesh", f.current)
}

func TestNavigationUntrackedSessionDoesNotUseUnrelatedHistory(t *testing.T) {
	f := newNavigationFixture(t)
	require.NoError(t, f.navigation().Focus(sessiontree.SessionTarget{Session: "session:notes"}))
	f.current = "review" // Native cmd+k is outside tracked navigation.
	require.ErrorContains(t, f.navigation().Previous(), "untracked")
	require.Equal(t, "review", f.current)
}

func TestNavigationSelectionFailureNeverRecordsSuccess(t *testing.T) {
	f := newNavigationFixture(t)
	require.NoError(t, f.navigation().Focus(sessiontree.SessionTarget{Session: "session:notes"}))
	f.fail = true
	require.ErrorContains(t, f.navigation().Focus(sessiontree.SessionTarget{Session: "session:review"}), "refused")
	f.fail = false
	require.ErrorContains(t, f.navigation().Previous(), "uncertain")
	require.Equal(t, "notes", f.current)
	// A successful explicit switch recovers without trusting the uncertain transition.
	require.NoError(t, f.navigation().Focus(sessiontree.SessionTarget{Session: "session:review"}))
	require.NoError(t, f.navigation().Previous())
	require.Equal(t, "notes", f.current)
}

func TestNavigationMissingTargetPreservesPrevious(t *testing.T) {
	f := newNavigationFixture(t)
	require.NoError(t, f.navigation().Focus(sessiontree.SessionTarget{Session: "session:notes"}))
	require.ErrorContains(t, f.navigation().Focus(sessiontree.SessionTarget{Session: "session:gone"}), "disappeared")
	require.NoError(t, f.navigation().Previous())
	require.Equal(t, "sesh", f.current)
}

func TestNavigationStateFailurePreventsSwitch(t *testing.T) {
	f := newNavigationFixture(t)
	state := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(state, "sesh"), []byte("not a directory"), 0600))
	t.Setenv("XDG_STATE_HOME", state)
	n := f.navigation()
	require.Error(t, n.Focus(sessiontree.SessionTarget{Session: "session:notes"}))
	require.Equal(t, "sesh", f.current)
}

func TestNavigationRejectsPickerAsOrigin(t *testing.T) {
	sh := shell.NewMockShell(t)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "block", "inspect", "-s", "block:picker", "block:picker", "--json").
		Return(`{"session_id":"session:sesh","block":{"block_id":"block:picker","window_id":"window:sesh","label":"sesh-picker:block:sesh"}}`, nil)
	_, err := NewNavigation(NewBackend(sh, "rex-test", testServer, "client:origin"), "block:picker")
	require.ErrorContains(t, err, "originating")
}

func TestNavigationOtherAppAndServerDoNotInheritHistory(t *testing.T) {
	f := newNavigationFixture(t)
	require.NoError(t, f.navigation().Focus(sessiontree.SessionTarget{Session: "session:notes"}))
	other, err := NewNavigation(NewBackend(f.sh, "rex-test", testServer, "client:other"), "block:notes")
	require.NoError(t, err)
	require.ErrorContains(t, other.Previous(), "previous")
	f.server = "run-2"
	require.ErrorContains(t, f.navigation().Previous(), "previous")
	require.Equal(t, "notes", f.current)
}

func TestNavigationServerRestartInvalidatesOpenPicker(t *testing.T) {
	f := newNavigationFixture(t)
	n := f.navigation()
	f.server = "run-2"
	require.ErrorContains(t, n.Focus(sessiontree.SessionTarget{Session: "session:notes"}), "restarted")
	require.Equal(t, "sesh", f.current)
}

func TestNavigationPreviousRejectsDeletedPaneOrSession(t *testing.T) {
	for _, id := range []string{"block:sesh", "session:sesh"} {
		t.Run(id, func(t *testing.T) {
			f := newNavigationFixture(t)
			require.NoError(t, f.navigation().Focus(sessiontree.SessionTarget{Session: "session:notes"}))
			f.inventory = strings.ReplaceAll(f.inventory, id, strings.Split(id, ":")[0]+":gone")
			require.ErrorContains(t, f.navigation().Previous(), "disappeared")
			require.Equal(t, "notes", f.current)
		})
	}
}

func TestNavigationPartialPaneFailureRestoresPickerButInvalidatesHistory(t *testing.T) {
	f := newNavigationFixture(t)
	f.paneFail = true
	require.ErrorContains(t, f.navigation().FocusFromPicker(
		sessiontree.PaneTarget{Session: "session:review", Window: "window:review", Pane: "block:review"}, "block:picker"), "pane disappeared")
	require.Equal(t, "sesh", f.current, "return to the error-bearing picker session")
	f.paneFail = false
	require.ErrorContains(t, f.navigation().Previous(), "uncertain")
}

func TestNavigationLockContentionPreventsSwitch(t *testing.T) {
	f := newNavigationFixture(t)
	n := f.navigation()
	store, err := newHistoryStore("rex:run-1", "client:origin")
	require.NoError(t, err)
	unlock, err := store.lock()
	require.NoError(t, err)
	defer unlock()
	require.ErrorContains(t, n.Focus(sessiontree.SessionTarget{Session: "session:notes"}), "in progress")
	require.Equal(t, "sesh", f.current)
}

func TestPickerLockContentionNeverRestoresOverAnotherNavigation(t *testing.T) {
	for _, directory := range []bool{false, true} {
		t.Run(map[bool]string{false: "live", true: "directory"}[directory], func(t *testing.T) {
			f := newNavigationFixture(t)
			n := f.navigation()
			path := t.TempDir()
			f.inventory = directoryResponse(t, `{"last_exit":null,"foreground":{"name":"zsh","cwd":"`+path+`"}}`, "")
			store, err := newHistoryStore("rex:run-1", "client:origin")
			require.NoError(t, err)
			unlock, err := store.lock()
			require.NoError(t, err)
			defer unlock()
			f.current = "notes" // The lock owner has moved the app away from this picker.
			if directory {
				err = n.ConnectDirectoryFromPicker(path, "block:picker")
			} else {
				err = n.FocusFromPicker(sessiontree.SessionTarget{Session: "session:review"}, "block:picker")
			}
			require.ErrorContains(t, err, "in progress")
			require.Equal(t, "notes", f.current, "a rejected transaction must not restore over the lock owner's session")
		})
	}
}

func TestPickerRestorationHoldsHistoryLockUntilAppRestorationFinishes(t *testing.T) {
	f := newNavigationFixture(t)
	n := f.navigation()
	f.paneFail = true
	var competingErr error
	restored := false
	f.onSelect = func() {
		if f.current == "sesh" {
			f.onSelect = nil
			restored = true
			// Deterministically attempt another transition inside the external restore call.
			competingErr = n.Focus(sessiontree.SessionTarget{Session: "session:notes"})
		}
	}
	require.ErrorContains(t, n.FocusFromPicker(
		sessiontree.PaneTarget{Session: "session:review", Window: "window:review", Pane: "block:review"}, "block:picker"), "pane disappeared")
	require.True(t, restored)
	require.ErrorContains(t, competingErr, "in progress")
	require.Equal(t, "sesh", f.current)
	f.paneFail = false
	require.ErrorContains(t, f.navigation().Previous(), "uncertain", "a competing transition must not commit over the failed operation")
}

func TestNavigationCommitFailureReportsSuccessfulSwitchWithoutUsableHistory(t *testing.T) {
	f := newNavigationFixture(t)
	n := f.navigation()
	store, err := newHistoryStore("rex:run-1", "client:origin")
	require.NoError(t, err)
	f.onSelect = func() {
		require.NoError(t, os.Remove(store.path))
		require.NoError(t, os.Mkdir(store.path, 0700))
	}
	require.ErrorContains(t, n.Focus(sessiontree.SessionTarget{Session: "session:notes"}), "navigation succeeded")
	require.Equal(t, "notes", f.current)
	require.Error(t, f.navigation().Previous())
}

func TestNavigationHistoryCommitFailureReturnsToErrorBearingPicker(t *testing.T) {
	f := newNavigationFixture(t)
	n := f.navigation()
	store, err := newHistoryStore("rex:run-1", "client:origin")
	require.NoError(t, err)
	f.onSelect = func() {
		f.onSelect = nil
		require.NoError(t, os.Remove(store.path))
		require.NoError(t, os.Mkdir(store.path, 0700))
	}
	require.ErrorContains(t, n.FocusFromPicker(
		sessiontree.SessionTarget{Session: "session:review"}, "block:picker"), "navigation succeeded")
	require.Equal(t, "sesh", f.current, "history errors must remain visible in the picker")
}

func TestNavigationDirectoryReuseRecordsRealOrigin(t *testing.T) {
	f := newNavigationFixture(t)
	path := t.TempDir()
	f.inventory = directoryResponse(t, `{"last_exit":null,"foreground":{"name":"zsh","cwd":"`+path+`"}}`, "")
	f.sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "-C", "client:origin", "do", "session.select", "session_id=session:1").
		RunAndReturn(f.selectSession).Once()
	require.NoError(t, f.navigation().ConnectDirectory(path))
	require.Equal(t, "1", f.current)
	store, err := newHistoryStore("rex:run-1", "client:origin")
	require.NoError(t, err)
	entry, err := store.load()
	require.NoError(t, err)
	require.Equal(t, "session:1", entry.Current)
	require.Equal(t, historyPane{Session: "session:sesh", Window: "window:sesh", Block: "block:sesh"}, entry.Previous)
}
