package rex

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/joshmedeski/sesh/v2/execwrap"
	"github.com/joshmedeski/sesh/v2/home"
	"github.com/joshmedeski/sesh/v2/oswrap"
	"github.com/joshmedeski/sesh/v2/shell"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const testInventory = `{
	"status":{"instance_id":"run-1","host_id":"host:local"},
	"list":{"sessions":[{"session_id":"session:1","label":"work"},{"session_id":"session:2","label":"plain"}]},
	"views":{
		"session:1":{"revision":1,"session_id":"session:1","active_window_id":"window:1","windows":[{"window_id":"window:1","focused_block_id":"block:1","layers":[{"blocks":[{"block_id":"block:1","creator_name":"com.superlogical.terminal","host_id":"host:local","label":"agent"}]},{"blocks":[{"block_id":"block:2","creator_name":"com.superlogical.terminal","label":"sesh-picker:origin"}]}]}]},
		"session:2":{"revision":1,"session_id":"session:2","active_window_id":"window:2","windows":[{"window_id":"window:2","focused_block_id":"block:3","layers":[{"blocks":[{"block_id":"block:3","creator_name":"com.superlogical.terminal","host_id":"host:local"}]}]}]}
	},
	"processes":{
		"block:1":{"data":{"last_exit":null,"foreground":{"name":"bun","script":"/bin/opencode","cwd":"/work"}}},
		"block:3":{"data":{"last_exit":null,"foreground":{"name":"zsh","cwd":"/plain"}}}
	}
}`

func TestSnapshotBatchFailuresStayVisible(t *testing.T) {
	for _, tc := range []struct {
		name, response, diagnostic string
		err                        error
	}{
		{name: "disconnected", err: errors.New("connection lost"), diagnostic: "connection lost"},
		{name: "invalid JSON", response: "{", diagnostic: "inventory"},
		{name: "missing identity", response: `{"list":{"sessions":[]}}`, diagnostic: "identity"},
		{name: "missing list", response: `{"status":{"instance_id":"run-1"}}`, diagnostic: "session list"},
		{name: "missing view", response: `{"status":{"instance_id":"run-1"},"list":{"sessions":[{"session_id":"session:1"}]}}`, diagnostic: "view"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sh := shell.NewMockShell(t)
			sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "do", "--all", "-e", mock.Anything).
				Return(tc.response, tc.err).Once()
			_, err := NewBackend(sh, "rex-test", testServer, "client:origin").Snapshot()
			require.ErrorContains(t, err, tc.diagnostic)
		})
	}
}

func TestSnapshotBatchProcessFailurePreservesStrictDirectoryChecks(t *testing.T) {
	for _, strict := range []bool{false, true} {
		t.Run(map[bool]string{false: "list", true: "directory"}[strict], func(t *testing.T) {
			var fixture map[string]json.RawMessage
			require.NoError(t, json.Unmarshal([]byte(testInventory), &fixture))
			fixture["processes"] = json.RawMessage(`{"block:1":{"error":"process disconnected"},"block:3":{"data":{"last_exit":null,"foreground":{"name":"zsh","cwd":"/plain"}}}}`)
			data, err := json.Marshal(fixture)
			require.NoError(t, err)
			sh := shell.NewMockShell(t)
			sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "do", "--all", "-e", mock.Anything).
				Return(string(data), nil).Once()
			got, err := NewBackend(sh, "rex-test", testServer, "client:origin").snapshot(strict)
			if strict {
				require.ErrorContains(t, err, "directory observation")
				require.ErrorContains(t, err, "process disconnected")
			} else {
				require.NoError(t, err)
				require.Empty(t, got.Sessions[0].Windows[0].Panes[0].Command)
				require.Equal(t, "/plain", got.Sessions[1].Windows[0].Panes[0].Path)
			}
		})
	}
}

func TestInventoryScriptComplete(t *testing.T) {
	output, err := runInventoryScript(t, "")
	require.NoError(t, err)
	require.JSONEq(t, testInventory, string(output))
}

// TestInventoryScript exercises the shipped collector without a Rex installation or server.
func TestInventoryScript(t *testing.T) {
	readView := func(t *testing.T, result inventoryResult) viewResult {
		t.Helper()
		view, err := decodeView(result.Views["session:1"], "session:1")
		require.NoError(t, err)
		return view
	}
	for _, tc := range []struct {
		name, setup, diagnostic string
		check                   func(*testing.T, inventoryResult)
	}{
		{
			name: "empty", setup: `fixture.list.sessions = {}`,
			check: func(t *testing.T, result inventoryResult) {
				require.NotNil(t, result.List.Sessions)
				require.Empty(t, result.List.Sessions)
				require.Empty(t, result.Views)
				require.Empty(t, result.Processes)
			},
		},
		{
			name: "empty windows", setup: `fixture.views["session:1"].windows = {}`,
			check: func(t *testing.T, result inventoryResult) {
				require.Empty(t, readView(t, result).Windows)
			},
		},
		{
			name: "empty layers", setup: `fixture.views["session:1"].windows[1].layers = {}`,
			check: func(t *testing.T, result inventoryResult) {
				require.Empty(t, readView(t, result).Windows[0].Layers)
			},
		},
		{
			name: "empty blocks", setup: `fixture.views["session:1"].windows[1].layers[1].blocks = {}`,
			check: func(t *testing.T, result inventoryResult) {
				require.Empty(t, readView(t, result).Windows[0].Layers[0].Blocks)
			},
		},
		{
			name: "missing windows", setup: `fixture.views["session:1"].windows = nil`,
			check: func(t *testing.T, result inventoryResult) {
				_, err := decodeView(result.Views["session:1"], "session:1")
				require.ErrorContains(t, err, "view")
			},
		},
		{
			name: "exited process", setup: `fixture.processes["block:1"].data = {last_exit = {exit_code = 0}}`,
			check: func(t *testing.T, result inventoryResult) {
				require.JSONEq(t, `{"last_exit":{"exit_code":0}}`, string(result.Processes["block:1"].Data))
			},
		},
		{
			name: "empty ancestors", setup: `fixture.processes["block:1"].data.ancestors = {}`,
			check: func(t *testing.T, result inventoryResult) {
				var process processResult
				require.NoError(t, json.Unmarshal(result.Processes["block:1"].Data, &process))
				require.NotNil(t, process.Ancestors)
				require.Empty(t, process.Ancestors)
				require.Equal(t, "bun", process.Foreground.Name)
			},
		},
		{
			name: "process failure", setup: `fail_method = "block.method"`,
			check: func(t *testing.T, result inventoryResult) {
				require.Len(t, result.Views, 2)
				require.Equal(t, "test RPC failure", result.Processes["block:1"].Error)
				require.Equal(t, "test RPC failure", result.Processes["block:3"].Error)
			},
		},
		{name: "status failure", setup: `fail_method = "server.status"`, diagnostic: "test RPC failure"},
		{name: "list failure", setup: `fail_method = "session.attach_all"`, diagnostic: "test RPC failure"},
		{name: "view failure", setup: `fail_method = "session.view"`, diagnostic: "test RPC failure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output, err := runInventoryScript(t, tc.setup)
			if tc.diagnostic != "" {
				require.ErrorContains(t, err, tc.diagnostic)
				require.Empty(t, output, "failed inventories must not publish partial JSON")
				return
			}
			require.NoError(t, err, "%s", output)
			var result inventoryResult
			require.NoError(t, json.Unmarshal(output, &result), "%s", output)
			tc.check(t, result)
		})
	}
}

// TestInventoryLive checks real Rex compatibility without changing sessions or focus.
func TestInventoryLive(t *testing.T) {
	endpoint := os.Getenv("SESH_REX_TEST_SERVER")
	if endpoint == "" {
		t.Skip("set SESH_REX_TEST_SERVER for read-only live inventory checks")
	}
	require.True(t, strings.HasPrefix(endpoint, "unix://"), "live checks require an explicit local server")
	binary, err := exec.LookPath("rex")
	require.NoError(t, err)
	sh := shell.NewShell(execwrap.NewExec(), home.NewHome(oswrap.NewOs()))
	backend := NewBackend(sh, binary, endpoint, "")
	got, err := backend.Snapshot()
	require.NoError(t, err)
	identity, err := backend.ServerIdentity()
	require.NoError(t, err)
	require.Equal(t, identity, got.Server)
	for _, session := range got.Sessions {
		for _, window := range session.Windows {
			for _, pane := range window.Panes {
				require.False(t, strings.HasPrefix(pane.Title, "sesh-picker:"))
			}
		}
	}
}
