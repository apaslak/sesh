package seshcli

import (
	"testing"

	"github.com/joshmedeski/sesh/v2/shell"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func rexSwitchArgs(mode ...string) []string {
	return append([]string{"--client", "client:origin", "--origin", "block:origin",
		"--rex-binary", "rex-test", "--rex-server", "unix:///test/rex.sock"}, mode...)
}

func TestRexSwitchRejectsInvalidModesAndIdentitiesBeforeCallingRex(t *testing.T) {
	for _, args := range [][]string{
		rexSwitchArgs(),
		rexSwitchArgs("--last", "--session", "session:1"),
		rexSwitchArgs("--session", "notes"),
		{"--last"},
		{"--last", "--client", "client:origin", "--origin", "block:origin", "--rex-binary", "rex-test", "--rex-server", "http://remote"},
		rexSwitchArgs("--last", "unexpected"),
	} {
		t.Run("", func(t *testing.T) {
			cmd := NewRexSwitchCommand(&BaseDeps{Shell: shell.NewMockShell(t)})
			cmd.SetArgs(args)
			require.Error(t, cmd.Execute())
		})
	}
}

func TestRexSwitchSharesHistoryAcrossCommandInvocations(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	sh := shell.NewMockShell(t)
	base := &BaseDeps{Shell: sh}
	sh.EXPECT().CmdCapture("rex-test", "-S", "unix:///test/rex.sock", "api", "call", "server.status", "{}").
		Return(`{"instance_id":"run-1"}`, nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", "unix:///test/rex.sock", "block", "inspect", "-s", "block:origin", "block:origin", "--json").
		Return(`{"session_id":"session:2","block":{"block_id":"block:origin","window_id":"window:2"}}`, nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", "unix:///test/rex.sock", "block", "inspect", "-s", "block:1", "block:1", "--json").
		Return(`{"session_id":"session:1","block":{"block_id":"block:1","window_id":"window:1"}}`, nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", "unix:///test/rex.sock", "do", "--all", "-e", mock.Anything).
		Return(`{"status":{"instance_id":"run-1"},"list":{"sessions":[{"session_id":"session:1"},{"session_id":"session:2"}]},
		"views":{
		"session:1":{"revision":1,"session_id":"session:1","windows":[{"window_id":"window:1","layers":[{"blocks":[{"block_id":"block:1"}]}]}]},
		"session:2":{"revision":1,"session_id":"session:2","windows":[{"window_id":"window:2","layers":[{"blocks":[{"block_id":"block:origin"}]}]}]}
		},"processes":{}}`, nil).Twice()
	first := sh.EXPECT().CmdCapture("rex-test", "-S", "unix:///test/rex.sock", "-C", "client:origin", "do", "session.select", "session_id=session:1").
		Return("", nil).Once()
	second := sh.EXPECT().CmdCapture("rex-test", "-S", "unix:///test/rex.sock", "-C", "client:origin", "do", "session.select",
		"session_id=session:2", "window_id=window:2").Return("", nil).Once().NotBefore(first)
	sh.EXPECT().CmdCapture("rex-test", "-S", "unix:///test/rex.sock", "api", "call", "session.focus_block",
		`{"session_id":"session:2","block_id":"block:origin"}`).Return(`{"revision":2}`, nil).Once().NotBefore(second)
	cmd := NewRexSwitchCommand(base)
	cmd.SetArgs(rexSwitchArgs("--session", "session:1"))
	require.NoError(t, cmd.Execute())
	cmd = NewRexSwitchCommand(base)
	cmd.SetArgs([]string{"--client", "client:origin", "--origin", "block:1", "--rex-binary", "rex-test",
		"--rex-server", "unix:///test/rex.sock", "--last"})
	require.NoError(t, cmd.Execute())
}

func TestRootRegistersRexSwitch(t *testing.T) {
	cmd, _, err := NewRootCommand("test").Find([]string{"rex-switch"})
	require.NoError(t, err)
	require.Equal(t, "rex-switch", cmd.Name())
}
