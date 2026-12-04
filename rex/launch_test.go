package rex

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/joshmedeski/sesh/v2/shell"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestLaunchHoldsLeaseBeforeCreatingLayerAndUntilChildIsReady(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	sh := shell.NewMockShell(t)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "server.status", "{}").
		Return(`{"instance_id":"run-1"}`, nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "block", "inspect", "-s", "block:1", "block:1", "--json").
		Return(`{"session_id":"session:1","block":{"block_id":"block:1","window_id":"window:1"}}`, nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "session.view", `{"session_id":"session:1"}`).
		Return(`{"revision":1,"session_id":"session:1","windows":[{"window_id":"window:1","layers":[{"blocks":[{"block_id":"block:1","creator_name":"com.superlogical.terminal"}]}]}]}`, nil)
	var startup string
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "session.new_layer", mock.Anything).
		RunAndReturn(func(_ string, args ...string) (string, error) {
			var input struct {
				Session string `json:"session_id"`
				Focus   bool   `json:"focus"`
				Layout  struct {
					Block struct {
						Label   string `json:"label"`
						Options struct {
							Command     []string `json:"command"`
							Shell       string   `json:"shell"`
							Interactive bool     `json:"interactive"`
						} `json:"options"`
					} `json:"block"`
				} `json:"layout"`
			}
			require.NoError(t, json.Unmarshal([]byte(args[len(args)-1]), &input))
			require.Equal(t, "session:1", input.Session)
			require.True(t, input.Focus)
			require.Equal(t, "sesh-picker:block:1", input.Layout.Block.Label)
			require.False(t, input.Layout.Block.Options.Interactive, "opening the picker must not initialize interactive shell plugins")
			require.NotEqual(t, "none", input.Layout.Block.Options.Shell)
			command := input.Layout.Block.Options.Command
			require.Equal(t, "/sesh-rex-test", command[0])
			for i, arg := range command {
				if arg == "--startup-lease" && i+1 < len(command) {
					startup = command[i+1]
				}
			}
			require.NotEmpty(t, startup)
			_, err := os.Stat(startup)
			require.NoError(t, err, "lease must already exist before starting a terminal")
			require.NoError(t, os.WriteFile(startup+".ready", []byte("ready"), 0600))
			return `{"layer_id":"layer:1","block_ids":["block:picker"]}`, nil
		})
	require.NoError(t, NewBackend(sh, "rex-test", testServer, "client:origin").Launch("block:1", "/sesh-rex-test"))
	_, err := os.Stat(startup)
	require.True(t, os.IsNotExist(err))
	_, err = os.Stat(startup + ".ready")
	require.True(t, os.IsNotExist(err))
}

func TestLaunchRejectsMovedOriginWithoutScanningOtherSessions(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	sh := shell.NewMockShell(t)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "server.status", "{}").Return(`{"instance_id":"run-1"}`, nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "block", "inspect", "-s", "block:1", "block:1", "--json").
		Return(`{"session_id":"session:1","block":{"block_id":"block:1","window_id":"window:old"}}`, nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "session.view", `{"session_id":"session:1"}`).
		Return(`{"revision":1,"session_id":"session:1","windows":[{"window_id":"window:new","layers":[{"blocks":[{"block_id":"block:1"}]}]}]}`, nil)
	require.ErrorContains(t, NewBackend(sh, "rex-test", testServer, "client:origin").Launch("block:1", "/sesh-test"), "moved")
}
