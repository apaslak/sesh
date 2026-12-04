package rex

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/joshmedeski/sesh/v2/execwrap"
	"github.com/joshmedeski/sesh/v2/home"
	"github.com/joshmedeski/sesh/v2/oswrap"
	"github.com/joshmedeski/sesh/v2/sessiontree"
	"github.com/joshmedeski/sesh/v2/shell"
	"github.com/stretchr/testify/require"
)

const testServer = "unix:///test/rex.sock"

func TestFinishPickerRestoresOriginOnlyWithoutSelection(t *testing.T) {
	for _, selected := range []bool{false, true} {
		t.Run(fmt.Sprint(selected), func(t *testing.T) {
			sh := shell.NewMockShell(t)
			if !selected {
				sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "focus", "-s", "block:origin", "block:origin").
					Return("", nil).Once()
			}
			require.NoError(t, NewBackend(sh, "rex-test", testServer, "client:origin").
				FinishPicker("block:origin", selected, nil))
		})
	}
}

func TestFinishPickerPreservesPickerAndRestoreErrors(t *testing.T) {
	sh := shell.NewMockShell(t)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "focus", "-s", "block:origin", "block:origin").
		Return("", errors.New("origin closed")).Once()
	err := NewBackend(sh, "rex-test", testServer, "client:origin").
		FinishPicker("block:origin", false, errors.New("picker failed"))
	require.ErrorContains(t, err, "origin closed")
	require.ErrorContains(t, err, "picker failed")
}

func snapshotExpectations(t *testing.T, sh *shell.MockShell) {
	t.Helper()
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "server.status", "{}").
		Return(`{"instance_id":"run-1","host_id":"host:local"}`, nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "session.list", "{}").
		Return(`{"sessions":[{"session_id":"session:1","label":"work"},{"session_id":"session:2","label":"plain"}]}`, nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "session.view", `{"session_id":"session:1"}`).
		Return(`{"revision":1,"session_id":"session:1","active_window_id":"window:1","windows":[{"window_id":"window:1","focused_block_id":"block:1","layers":[{"kind":"tiled","blocks":[{"block_id":"block:1","creator_name":"com.superlogical.terminal","host_id":"host:local","label":"agent"}]},{"kind":"floating","blocks":[{"block_id":"block:2","creator_name":"com.superlogical.terminal","label":"sesh-picker:origin"}]}]}]}`, nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "session.view", `{"session_id":"session:2"}`).
		Return(`{"revision":1,"session_id":"session:2","active_window_id":"window:2","windows":[{"window_id":"window:2","focused_block_id":"block:3","layers":[{"kind":"tiled","blocks":[{"block_id":"block:3","creator_name":"com.superlogical.terminal","host_id":"host:local"}]}]}]}`, nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "block.method", `{"session_id":"session:1","block_id":"block:1","method":"process"}`).
		Return(`{"last_exit":null,"foreground":{"name":"bun","script":"/bin/opencode","cwd":"/work"}}`, nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "block.method", `{"session_id":"session:2","block_id":"block:3","method":"process"}`).
		Return(`{"last_exit":null,"foreground":{"name":"zsh","cwd":"/plain"}}`, nil)
}

func TestSnapshotIncludesAllSessionsAndLayers(t *testing.T) {
	sh := shell.NewMockShell(t)
	snapshotExpectations(t, sh)
	got, err := NewBackend(sh, "rex-test", testServer, "client:origin").Snapshot()
	require.NoError(t, err)
	require.Equal(t, "rex:run-1", got.Server)
	require.Len(t, got.Sessions, 2)
	require.Len(t, got.Sessions[0].Windows[0].Panes, 1)
	require.Equal(t, "block:1", got.Sessions[0].Windows[0].Panes[0].ID)
	require.Contains(t, got.Sessions[0].Windows[0].Panes[0].Command, "opencode")
	require.Equal(t, "/plain", got.Sessions[1].Windows[0].Panes[0].Path)
}

func TestFocusUsesOriginClientAndExactTarget(t *testing.T) {
	sh := shell.NewMockShell(t)
	snapshotExpectations(t, sh)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "block", "inspect", "-s", "block:picker", "block:picker", "--json").
		Return(`{"session_id":"session:2","block":{"block_id":"block:picker","window_id":"window:2"}}`, nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "-C", "client:origin", "do", "session.select", "session_id=session:1", "window_id=window:1").
		Return("", nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "session.focus_block", `{"session_id":"session:1","block_id":"block:1"}`).
		Return(`{"revision":2}`, nil)
	require.NoError(t, NewBackend(sh, "rex-test", testServer, "client:origin").FocusFromPicker(
		sessiontree.PaneTarget{Session: "session:1", Window: "window:1", Pane: "block:1"}, "block:picker"))
}

func TestFocusFailureReturnsToPickerAfterCrossSessionSelection(t *testing.T) {
	for _, restoreFails := range []bool{false, true} {
		t.Run(fmt.Sprint(restoreFails), func(t *testing.T) {
			sh := shell.NewMockShell(t)
			snapshotExpectations(t, sh)
			sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "block", "inspect", "-s", "block:picker", "block:picker", "--json").
				Return(`{"session_id":"session:2","block":{"block_id":"block:picker","window_id":"window:2"}}`, nil).Once()
			selected := sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "-C", "client:origin", "do", "session.select", "session_id=session:1", "window_id=window:1").
				Return("", nil).Once()
			failed := sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "session.focus_block", `{"session_id":"session:1","block_id":"block:1"}`).
				Return("", errors.New("pane disappeared")).Once().NotBefore(selected)
			var restoreErr error
			if restoreFails {
				restoreErr = errors.New("app disconnected")
			}
			sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "-C", "client:origin", "do", "session.select", "session_id=session:2", "window_id=window:2").
				Return("", restoreErr).Once().NotBefore(failed)
			err := NewBackend(sh, "rex-test", testServer, "client:origin").FocusFromPicker(
				sessiontree.PaneTarget{Session: "session:1", Window: "window:1", Pane: "block:1"}, "block:picker")
			require.ErrorContains(t, err, "pane disappeared")
			if restoreFails {
				require.ErrorContains(t, err, "app disconnected")
			}
		})
	}
}

func TestFocusMissingTargetNeverNavigates(t *testing.T) {
	sh := shell.NewMockShell(t)
	snapshotExpectations(t, sh)
	require.Error(t, NewBackend(sh, "rex-test", testServer, "client:origin").Focus(sessiontree.PaneTarget{Session: "session:1", Window: "window:missing", Pane: "block:1"}))
}

func TestFocusRefusalDoesNotChangeServerFocus(t *testing.T) {
	sh := shell.NewMockShell(t)
	snapshotExpectations(t, sh)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "block", "inspect", "-s", "block:picker", "block:picker", "--json").
		Return(`{"session_id":"session:2","block":{"block_id":"block:picker","window_id":"window:2"}}`, nil)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "-C", "client:origin", "do", "session.select", "session_id=session:1", "window_id=window:1").
		Return("", errors.New("Remote Control refused"))
	require.ErrorContains(t, NewBackend(sh, "rex-test", testServer, "client:origin").FocusFromPicker(
		sessiontree.PaneTarget{Session: "session:1", Window: "window:1", Pane: "block:1"}, "block:picker"), "refused")
}

func TestFocusFromPickerRejectsInvalidPlacementBeforeNavigation(t *testing.T) {
	sh := shell.NewMockShell(t)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "block", "inspect", "-s", "block:picker", "block:picker", "--json").
		Return(`{"session_id":"session:2","block":{"block_id":"block:other","window_id":"window:2"}}`, nil)
	require.ErrorContains(t, NewBackend(sh, "rex-test", testServer, "client:origin").FocusFromPicker(
		sessiontree.PaneTarget{Session: "session:1", Window: "window:1", Pane: "block:1"}, "block:picker"), "placement")
}

func TestSnapshotRejectsMissingServerIdentity(t *testing.T) {
	sh := shell.NewMockShell(t)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "server.status", "{}").Return(`{}`, nil)
	_, err := NewBackend(sh, "rex-test", testServer, "client:origin").Snapshot()
	require.Error(t, err)
}

func TestSnapshotDoesNotTurnRPCFailureIntoEmptyList(t *testing.T) {
	sh := shell.NewMockShell(t)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "server.status", "{}").Return("", errors.New("disconnected"))
	_, err := NewBackend(sh, "rex-test", testServer, "client:origin").Snapshot()
	require.ErrorContains(t, err, "disconnected")
}

func TestSnapshotRejectsIncompleteSessionView(t *testing.T) {
	for _, view := range []string{
		`{"session_id":"session:1"}`,
		`{"session_id":"session:1","revision":1}`,
		`{"session_id":"session:1","revision":1,"windows":null}`,
		`{"session_id":"session:1","revision":1,"windows":[{"window_id":"window:1"}]}`,
		`{"session_id":"session:1","revision":1,"windows":[{"window_id":"window:1","layers":null}]}`,
		`{"session_id":"session:1","revision":1,"windows":[{"window_id":"window:1","layers":[{}]}]}`,
		`{"session_id":"session:1","revision":1,"windows":[{"window_id":"window:1","layers":[{"blocks":null}]}]}`,
	} {
		t.Run(view, func(t *testing.T) {
			sh := shell.NewMockShell(t)
			sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "server.status", "{}").Return(`{"instance_id":"run-1"}`, nil)
			sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "session.list", "{}").Return(`{"sessions":[{"session_id":"session:1","label":"work"}]}`, nil)
			sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "session.view", `{"session_id":"session:1"}`).Return(view, nil)
			_, err := NewBackend(sh, "rex-test", testServer, "client:origin").Snapshot()
			require.ErrorContains(t, err, "view")
		})
	}
}

func TestDecodeViewAcceptsExplicitlyEmptyInventories(t *testing.T) {
	for _, view := range []string{
		`{"session_id":"session:1","revision":1,"windows":[]}`,
		`{"session_id":"session:1","revision":1,"windows":[{"layers":[]}]}`,
		`{"session_id":"session:1","revision":1,"windows":[{"layers":[{"blocks":[]}]}]}`,
	} {
		t.Run(view, func(t *testing.T) {
			_, err := decodeView([]byte(view), "session:1")
			require.NoError(t, err)
		})
	}
}

func TestRexErrorsKeepServerDiagnostic(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "rex-error")
	require.NoError(t, os.WriteFile(binary, []byte("#!/bin/sh\necho 'Remote Control refused: enable it in Settings' >&2\nexit 1\n"), 0700))
	sh := shell.NewShell(execwrap.NewExec(), home.NewHome(oswrap.NewOs()))
	_, err := NewBackend(sh, binary, testServer, "client:origin").rawCall("server.status", "{}")
	require.ErrorContains(t, err, "enable it in Settings")
}

func TestServerIdentityDoesNotQuerySessionOrProcessInventory(t *testing.T) {
	sh := shell.NewMockShell(t)
	sh.EXPECT().CmdCapture("rex-test", "-S", testServer, "api", "call", "server.status", "{}").
		Return(`{"instance_id":"run-1"}`, nil)
	identity, err := NewBackend(sh, "rex-test", testServer, "client:origin").ServerIdentity()
	require.NoError(t, err)
	require.Equal(t, "rex:run-1", identity)
}
