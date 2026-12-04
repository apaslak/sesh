package picker

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/joshmedeski/sesh/v2/sessiontree"
	"github.com/stretchr/testify/require"
)

func neovimFixture() TreeData {
	data := treeFixture()
	data.Topology.Sessions[0].Windows[0].Panes[0].Editor = &sessiontree.Editor{Directory: "/editor/project"}
	data.Topology.Sessions[1].Windows[0].Panes[0].Editor = &sessiontree.Editor{}
	return data
}

func TestNeovimSourceIsOptIn(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		m := NewTreeModelWithOptions(nil, "", TreeOptions{Label: "Rex", LiveSourceLabel: "rex", FindOnly: true, Neovim: enabled})
		m.accept(neovimFixture())
		m = updateTree(t, m, tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
		if enabled {
			require.Equal(t, TreeNeovim, m.source)
			require.Contains(t, ansi.Strip(m.View().Content), "^v neovim")
		} else {
			require.Equal(t, TreeTmux, m.source)
			require.NotContains(t, ansi.Strip(m.View().Content), "^v neovim")
		}
	}
	m := NewTreeModel(nil, "")
	m.accept(treeFixture())
	m.cursor = 1
	m = updateTree(t, m, tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	require.Zero(t, m.cursor)
}

func TestNeovimRowsSearchAndExactNavigation(t *testing.T) {
	m := NewTreeModelWithOptions(nil, "", TreeOptions{Neovim: true})
	m = updateTree(t, m, tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	m.accept(neovimFixture())
	require.Len(t, m.rows, 2, "include editors even in sessions containing OpenCode")
	view := ansi.Strip(m.View().Content)
	require.Contains(t, view, "work")
	require.Contains(t, view, "/editor/project")
	require.Contains(t, view, "plain")
	require.Contains(t, view, "path unavailable")
	require.NotContains(t, view, "/pane/shell")
	require.NotContains(t, view, "working")
	m.input.SetValue("editor/project")
	m.filter("")
	require.Len(t, m.rows, 1)
	m = updateTree(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	chosen, ok := m.Chosen()
	require.True(t, ok)
	require.Equal(t, TreeLiveSelection{Target: sessiontree.PaneTarget{Session: "$1", Window: "@1", Pane: "%1"}}, chosen)
}

func TestNeovimReturnRestoresMainList(t *testing.T) {
	m := NewTreeModelWithOptions(nil, "work", TreeOptions{Neovim: true})
	m.accept(neovimFixture())
	m.cursor = 1
	key := m.selectedKey()
	m = updateTree(t, m, tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	require.Empty(t, m.input.Value(), "agent search must not hide editors on entry")
	m = updateTree(t, m, treeLoaded{generation: m.generation - 1, data: treeFixture()})
	require.Empty(t, m.rows, "ignore responses from the previous source")
	m.accept(neovimFixture())
	m.input.SetValue("project")
	m = updateTree(t, m, tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
	m.accept(neovimFixture())
	require.Equal(t, "work", m.input.Value())
	require.Equal(t, key, m.selectedKey())
}

func TestNeovimEmptyAndFailedInventory(t *testing.T) {
	m := NewTreeModelWithOptions(nil, "", TreeOptions{Neovim: true})
	m = updateTree(t, m, tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	m.accept(treeFixture())
	require.Contains(t, ansi.Strip(m.View().Content), "No Neovim instances")
	m = updateTree(t, m, treeLoaded{generation: m.generation, err: errors.New("incomplete discovery")})
	view := ansi.Strip(m.View().Content)
	require.NotContains(t, view, "No Neovim instances")
	require.Contains(t, view, "discovery unavailable")
	m.accept(neovimFixture())
	m = updateTree(t, m, treeLoaded{generation: m.generation, err: errors.New("disconnected")})
	require.Contains(t, ansi.Strip(m.View().Content), "Refresh failed: disconnected")
}

func TestNeovimLabelsAreSanitized(t *testing.T) {
	data := neovimFixture()
	data.Topology.Sessions[0].Name = "\x1b[31mwork\n"
	data.Topology.Sessions[0].Windows[0].Panes[0].Editor.Directory = "/editor/\nproject\x1b[31m"
	m := NewTreeModelWithOptions(nil, "", TreeOptions{Neovim: true})
	m = updateTree(t, m, tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	m.accept(data)
	require.Equal(t, "work ", m.rows[0].label)
	require.Equal(t, "/editor/ project", m.rows[0].editor.Directory)
	for _, width := range []int{1, 10, 40, 100} {
		rendered := renderTreeRow(m.rows[0], width, "", true)
		require.LessOrEqual(t, ansi.StringWidth(rendered), width)
	}
}
