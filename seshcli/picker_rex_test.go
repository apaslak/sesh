package seshcli

import (
	"errors"
	"testing"

	"github.com/joshmedeski/sesh/v2/shell"
	"github.com/stretchr/testify/require"
)

func TestRexPickerDoesNotBuildTmuxDependencies(t *testing.T) {
	t.Setenv("REX_CLIENT", "")
	cmd := NewPickerCommand(nil)
	cmd.SetArgs([]string{"--rex"})
	err := cmd.Execute()
	require.ErrorContains(t, err, "originating Rex client")
}

func TestRexFinderResolvesOnlyWhenFindModeIsUsed(t *testing.T) {
	sh := shell.NewMockShell(t)
	lookups := 0
	find := newRexFinder(sh, func(name string) (string, error) {
		lookups++
		require.Equal(t, "fd", name)
		return "/tools/fd", nil
	}, "/bin/zsh")
	require.Zero(t, lookups, "opening the live list must not initialize directory search")
	sh.EXPECT().ListCmd("/tools/fd", "-H", "-d", "2", "-t", "d", "-E", ".Trash", ".", "/home/amy").
		Return([]string{"/home/amy/project/"}, nil).Twice()
	for i := 0; i < 2; i++ {
		entries, err := find("/home/amy")
		require.NoError(t, err)
		require.Equal(t, "/home/amy/project/", entries.OrderedIndex[0])
	}
	require.Equal(t, 1, lookups)
}

func TestRexFinderFallsBackToInteractivePathOnce(t *testing.T) {
	sh := shell.NewMockShell(t)
	lookups := 0
	find := newRexFinder(sh, func(name string) (string, error) {
		lookups++
		if name == "fd" {
			return "", errors.New("not on login PATH")
		}
		require.Equal(t, "/interactive/bin/fd", name)
		return name, nil
	}, "/bin/zsh")
	require.Zero(t, lookups)
	sh.EXPECT().CmdCapture("/bin/zsh", "-lic", `printf '\036sesh-fd:%s\n' "$(command -v fd)"`).
		Return("shell startup banner\n\x1esesh-fd:/interactive/bin/fd\n", nil).Once()
	sh.EXPECT().ListCmd("/interactive/bin/fd", "-H", "-d", "2", "-t", "d", "-E", ".Trash", ".", "/home/amy").
		Return([]string{"/home/amy/project/"}, nil).Twice()
	for i := 0; i < 2; i++ {
		entries, err := find("/home/amy")
		require.NoError(t, err)
		require.Len(t, entries.OrderedIndex, 1)
	}
	require.Equal(t, 2, lookups)
}

func TestRexFinderRejectsMissingExternalBinary(t *testing.T) {
	sh := shell.NewMockShell(t)
	find := newRexFinder(sh, func(string) (string, error) { return "", errors.New("missing") }, "/bin/zsh")
	sh.EXPECT().CmdCapture("/bin/zsh", "-lic", `printf '\036sesh-fd:%s\n' "$(command -v fd)"`).
		Return("\x1esesh-fd:fd is a shell function\n", nil)
	_, err := find("/home/amy")
	require.ErrorContains(t, err, "directory search requires fd")
}

func TestRexPickerRejectsMixedBackends(t *testing.T) {
	cmd := NewPickerCommand(nil)
	cmd.SetArgs([]string{"--rex", "--tree"})
	require.ErrorContains(t, cmd.Execute(), "cannot combine")
}

func TestRexPickerFlags(t *testing.T) {
	cmd := NewPickerCommand(nil)
	for _, name := range []string{"rex", "client", "origin", "launch", "rex-binary", "startup-lease"} {
		require.NotNil(t, cmd.Flags().Lookup(name), name)
	}
}
