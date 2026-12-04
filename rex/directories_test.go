package rex

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/joshmedeski/sesh/v2/shell"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func directoryInventory(t *testing.T, sh *shell.MockShell, cwd string) *shell.MockShell_CmdCapture_Call {
	t.Helper()
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "server.status", "{}").Return(`{"instance_id":"run-1","host_id":"host:local"}`, nil)
	data, err := json.Marshal(struct {
		LastExit   *int              `json:"last_exit"`
		Foreground map[string]string `json:"foreground"`
	}{Foreground: map[string]string{"name": "zsh", "cwd": cwd}})
	require.NoError(t, err)
	return sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "do", "--all", "-e", mock.Anything).
		Return(directoryResponse(t, string(data), ""), nil)
}

// directoryResponse supplies one terminal's observation without changing the creation scenario.
func directoryResponse(t *testing.T, process, processError string) string {
	t.Helper()
	observation, err := json.Marshal(struct {
		Data  json.RawMessage `json:"data,omitempty"`
		Error string          `json:"error,omitempty"`
	}{Data: json.RawMessage(process), Error: processError})
	require.NoError(t, err)
	return `{"status":{"instance_id":"run-1","host_id":"host:local"},"list":{"sessions":[{"session_id":"session:1","label":"existing"}]},
		"views":{"session:1":{"revision":1,"session_id":"session:1","active_window_id":"window:1","windows":[{"window_id":"window:1","focused_block_id":"block:1","layers":[{"blocks":[{"block_id":"block:1","creator_name":"com.superlogical.terminal","host_id":"host:local"}]}]}]}},
		"processes":{"block:1":` + string(observation) + `}}`
}

func TestConnectDirectoryRefusesIncompleteProcessObservations(t *testing.T) {
	for _, malformed := range []bool{false, true} {
		t.Run(map[bool]string{false: "RPC failure", true: "malformed response"}[malformed], func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			sh := shell.NewMockShell(t)
			call := directoryInventory(t, sh, t.TempDir())
			if malformed {
				call.Return(directoryResponse(t, `{}`, ""), nil)
			} else {
				call.Return(directoryResponse(t, "", "process disconnected"), nil)
			}
			creates := 0
			sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "session.create", mock.Anything).
				RunAndReturn(func(_ string, _ ...string) (string, error) {
					creates++
					return "", errors.New("unexpected creation")
				}).Maybe()
			err := NewBackend(sh, "rex-test", testServer, "client:origin").ConnectDirectory(t.TempDir())
			require.ErrorContains(t, err, "observation")
			require.Zero(t, creates)
		})
	}
}

func TestConnectDirectoryUsesOwningShellNotForegroundCommandCwd(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	target := t.TempDir()
	sh := shell.NewMockShell(t)
	data, err := json.Marshal(struct {
		LastExit   *int                `json:"last_exit"`
		Foreground map[string]string   `json:"foreground"`
		Ancestors  []map[string]string `json:"ancestors"`
	}{
		Foreground: map[string]string{"name": "worker", "cwd": target},
		Ancestors:  []map[string]string{{"name": "zsh", "cwd": "/owning-shell"}},
	})
	require.NoError(t, err)
	directoryInventory(t, sh, "").Return(directoryResponse(t, string(data), ""), nil)
	calls := 0
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "session.create", mock.Anything).
		RunAndReturn(func(_ string, _ ...string) (string, error) {
			calls++
			return "", errors.New("creation reached")
		}).Once()
	// Reusing the foreground cwd would instead navigate the unrelated session.
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "-C", "client:origin", "do", "session.select", "session_id=session:1").
		Return("", nil).Maybe()
	err = NewBackend(sh, "rex-test", testServer, "client:origin").ConnectDirectory(target)
	require.ErrorContains(t, err, "creation reached")
	require.Equal(t, 1, calls)
}

func TestConnectDirectoryRefusesUnknownOwningShell(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	target := t.TempDir()
	sh := shell.NewMockShell(t)
	data, err := json.Marshal(struct {
		LastExit   *int              `json:"last_exit"`
		Foreground map[string]string `json:"foreground"`
		Child      map[string]string `json:"child"`
	}{
		Foreground: map[string]string{"name": "elvish", "cwd": target},
		Child:      map[string]string{"name": "elvish", "cwd": target},
	})
	require.NoError(t, err)
	directoryInventory(t, sh, "").Return(directoryResponse(t, string(data), ""), nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "session.create", mock.Anything).
		Return("", errors.New("unexpected creation")).Maybe()

	err = NewBackend(sh, "rex-test", testServer, "client:origin").ConnectDirectory(target)
	require.ErrorContains(t, err, "owning shell")
	sh.AssertNotCalled(t, "CmdCapture", "rex-test", "-S", testServer, "api", "call", "session.create", mock.Anything)
}

func TestConnectDirectoryReusesCanonicalPath(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	link := filepath.Join(t.TempDir(), "alias")
	require.NoError(t, os.Symlink(dir, link))
	sh := shell.NewMockShell(t)
	// One locked directory observation, then fresh target validation before focus.
	directoryInventory(t, sh, dir).Twice()
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "-C", "client:origin", "do", "session.select", "session_id=session:1").Return("", nil)
	require.NoError(t, NewBackend(sh, "rex-test", testServer, "client:origin").ConnectDirectory(link))
}

func TestConnectDirectoryRejectsMissingOrDeniedPath(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	for _, path := range []string{filepath.Join(t.TempDir(), "missing"), filepath.Join(t.TempDir(), "file")} {
		t.Run(path, func(t *testing.T) {
			sh := shell.NewMockShell(t)
			require.Error(t, NewBackend(sh, "rex-test", testServer, "client:origin").ConnectDirectory(path))
		})
	}
}

func TestCanonicalDirectoryDecodesFileURLAndRejectsRemoteHost(t *testing.T) {
	dir := t.TempDir()
	path, err := CanonicalDirectory(dir)
	require.NoError(t, err)
	fromURL, err := CanonicalDirectory("file://" + dir)
	require.NoError(t, err)
	require.Equal(t, path, fromURL)
	_, err = CanonicalDirectory("file://some-other-machine" + dir)
	require.Error(t, err)
}

func TestConnectDirectoryCreatesOnceAndRegistrySurvivesShellCwdChange(t *testing.T) {
	for _, uncertain := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "uncertain"}[uncertain], func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			selected, err := CanonicalDirectory(t.TempDir())
			require.NoError(t, err)
			sh := shell.NewMockShell(t)
			created, creates := false, 0
			sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "server.status", "{}").Return(`{"instance_id":"run-1","host_id":"host:local"}`, nil)
			sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "do", "--all", "-e", mock.Anything).
				RunAndReturn(func(_ string, _ ...string) (string, error) {
					if created {
						return `{"status":{"instance_id":"run-1","host_id":"host:local"},"list":{"sessions":[{"session_id":"session:2","label":"created"}]},
							"views":{"session:2":{"revision":1,"session_id":"session:2","windows":[{"window_id":"window:2","layers":[{"blocks":[{"block_id":"block:2","creator_name":"com.superlogical.terminal","host_id":"host:local"}]}]}]}},
							"processes":{"block:2":{"data":{"last_exit":null,"foreground":{"name":"zsh","cwd":"/changed"}}}}}`, nil
					}
					return `{"status":{"instance_id":"run-1","host_id":"host:local"},"list":{"sessions":[]}}`, nil
				})
			sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "session.create", mock.Anything).
				RunAndReturn(func(_ string, args ...string) (string, error) {
					creates++
					var payload struct {
						Windows []struct {
							Layout struct {
								Block struct {
									Options struct {
										Cwd     string   `json:"cwd"`
										Command []string `json:"command"`
									} `json:"options"`
								} `json:"block"`
							} `json:"layout"`
						} `json:"initial_windows"`
					}
					require.NoError(t, json.Unmarshal([]byte(args[len(args)-1]), &payload))
					require.Len(t, payload.Windows, 1)
					require.Equal(t, selected, payload.Windows[0].Layout.Block.Options.Cwd)
					if uncertain {
						return "", errors.New("response lost")
					}
					command := payload.Windows[0].Layout.Block.Options.Command
					require.Len(t, command, 7)
					require.NoError(t, os.WriteFile(command[5], []byte("ready"), 0600))
					created = true
					return `{"session_id":"session:2"}`, nil
				}).Once()
			if !uncertain {
				sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "-C", "client:origin", "do", "session.select", "session_id=session:2").Return("", nil).Twice()
			}
			backend := NewBackend(sh, "rex-test", testServer, "client:origin")
			first, second := backend.ConnectDirectory(selected), backend.ConnectDirectory(selected)
			if uncertain {
				require.ErrorContains(t, first, "response lost")
				require.ErrorContains(t, second, "uncertain")
			} else {
				require.NoError(t, first)
				require.NoError(t, second)
			}
			require.Equal(t, 1, creates)
		})
	}
}

func TestConnectDirectoryDiscardsFailedStartupInsteadOfRegisteringHome(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	selected := t.TempDir()
	sh := shell.NewMockShell(t)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "server.status", "{}").
		Return(`{"instance_id":"run-1","host_id":"host:local"}`, nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "do", "--all", "-e", mock.Anything).
		Return(`{"status":{"instance_id":"run-1","host_id":"host:local"},"list":{"sessions":[]}}`, nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "session.create", mock.Anything).
		RunAndReturn(func(_ string, args ...string) (string, error) {
			var payload struct {
				Windows []struct {
					Layout struct {
						Block struct {
							Options struct {
								Command []string `json:"command"`
							} `json:"options"`
						} `json:"block"`
					} `json:"layout"`
				} `json:"initial_windows"`
			}
			require.NoError(t, json.Unmarshal([]byte(args[len(args)-1]), &payload))
			command := payload.Windows[0].Layout.Block.Options.Command
			require.Len(t, command, 7)
			require.NoError(t, os.WriteFile(command[5], []byte("error"), 0600))
			return `{"session_id":"session:failed"}`, nil
		}).Once()
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "session.destroy", `{"session_id":"session:failed"}`).
		Return(`{}`, nil).Once()
	err := NewBackend(sh, "rex-test", testServer, "client:origin").ConnectDirectory(selected)
	require.ErrorContains(t, err, "no longer accessible")
}
