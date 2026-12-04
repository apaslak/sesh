package seshcli

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/joshmedeski/sesh/v2/connector"
	"github.com/joshmedeski/sesh/v2/lister"
	"github.com/joshmedeski/sesh/v2/model"
	"github.com/joshmedeski/sesh/v2/picker"
	"github.com/joshmedeski/sesh/v2/shell"
	"github.com/joshmedeski/sesh/v2/tmux"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestTreeNavigationFailureKeepsPickerOpen(t *testing.T) {
	for _, find := range []bool{false, true} {
		name := "pane"
		if find {
			name = "directory"
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			sh := shell.NewMockShell(t)
			tm := tmux.NewMockTmux(t)
			tm.EXPECT().IsAttached().Return(true).Once()
			tm.EXPECT().ResolveClient().Return("/dev/ttys123").Once()
			sh.EXPECT().Cmd("tmux", "display-message", "-p", "#{socket_path}:#{pid}").Return("server", nil)
			sh.EXPECT().ListCmd("tmux", "list-panes", "-a", "-F", mock.Anything).
				Return([]string{"$1\twork\t@1\t0\tmain\t1\t%1\t0\t1\topencode\t/work\tagent"}, nil)
			deps := &Deps{BaseDeps: BaseDeps{Shell: sh}, Tmux: tm, Config: model.Config{TmuxCommand: "tmux"}}
			if find {
				home := t.TempDir()
				t.Setenv("HOME", home)
				sh.EXPECT().ListCmd("fd", "-H", "-d", "2", "-t", "d", "-E", ".Trash", ".", home).
					Return([]string{"/missing/project"}, nil).Once()
				co := connector.NewMockConnector(t)
				co.EXPECT().Connect("/missing/project", model.ConnectOpts{}).Return("", errors.New("directory disappeared")).Once()
				deps.Connector = co
			} else {
				sh.EXPECT().Cmd("tmux", "display-message", "-p", "-t", "$1:@1.%1", "#{session_id}").Return("$1", nil).Once()
				sh.EXPECT().Cmd("tmux", "switch-client", "-c", "/dev/ttys123", "-t", "$1:@1.%1").
					Return("", errors.New("pane disappeared")).Once()
			}
			cmd := NewPickerCommand(nil)
			err := runTreePickerWith(cmd, deps, func(fetch picker.TreeFetchFunc, query string, options picker.TreeOptions) (picker.TreeSelection, bool, error) {
				m := picker.NewTreeModelWithOptions(fetch, query, options)
				var current tea.Model = m
				apply := func(msg tea.Msg) tea.Cmd {
					next, command := current.Update(msg)
					current = next
					return command
				}
				var load tea.Cmd
				if find {
					load = apply(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
				} else {
					switch batch := m.Init()().(type) {
					case tea.BatchMsg:
						load = batch[0]
					default:
						t.Fatal("expected initial load batch")
					}
				}
				require.NotNil(t, load)
				apply(load())
				open := apply(tea.KeyPressMsg{Code: tea.KeyEnter})
				require.NotNil(t, open)
				result := open()
				_, quit := result.(tea.QuitMsg)
				require.False(t, quit, "Enter must open inside the running picker")
				require.Nil(t, apply(result), "a failed operation must not quit")
				require.Contains(t, current.View().Content, "disappeared")
				require.Nil(t, apply(tea.KeyPressMsg{Code: tea.KeyEnter}))
				require.NotContains(t, current.View().Content, "Could not open:")
				require.NotNil(t, apply(tea.KeyPressMsg{Code: tea.KeyEscape}))
				return nil, false, nil
			})
			require.NoError(t, err)
		})
	}
}

func TestPickerTreeFlag(t *testing.T) {
	cmd := NewPickerCommand(&BaseDeps{})
	require.NotNil(t, cmd.Flags().Lookup("tree"))
}

func TestTreeSourceLoaders(t *testing.T) {
	for _, tc := range []struct {
		source picker.TreeSource
		opts   lister.ListOptions
	}{
		{picker.TreeConfig, lister.ListOptions{Config: true}},
		{picker.TreeZoxide, lister.ListOptions{Zoxide: true}},
	} {
		li := lister.NewMockLister(t)
		entries := model.SeshSessions{Directory: model.SeshSessionMap{"entry": {Name: "entry", Src: "config"}}, OrderedIndex: []string{"entry"}}
		li.EXPECT().List(tc.opts).Return(entries, nil)
		fetch := treeFetch(&Deps{Lister: li}, nil, nil)
		data, err := fetch(tc.source)
		require.NoError(t, err)
		require.Equal(t, entries, data.Entries)
	}
}

func TestTreeDirectorySearch(t *testing.T) {
	sh := shell.NewMockShell(t)
	sh.EXPECT().ListCmd("fd", "-H", "-d", "2", "-t", "d", "-E", ".Trash", ".", "/home/amy").Return([]string{"/home/amy/project/"}, nil)
	entries, err := treeFind(sh, "/home/amy")
	require.NoError(t, err)
	require.Equal(t, "/home/amy/project/", entries.Directory[entries.OrderedIndex[0]].Name)
}

func TestTreeMissingStatusStorageDoesNotBlockNavigation(t *testing.T) {
	sh := shell.NewMockShell(t)
	sh.EXPECT().Cmd("tmux", "display-message", "-p", "#{socket_path}:#{pid}").Return("server", nil)
	sh.EXPECT().ListCmd("tmux", "list-panes", "-a", "-F", mock.Anything).Return([]string{"$1\twork\t@1\t0\tmain\t1\t%1\t0\t1\topencode\t/work\tagent"}, nil)
	data, err := treeFetch(&Deps{}, tmux.NewTreeBackend(sh, "tmux"), nil)(picker.TreeTmux)
	require.NoError(t, err)
	require.Len(t, data.Topology.Sessions, 1)
	require.Empty(t, data.Statuses)
}
