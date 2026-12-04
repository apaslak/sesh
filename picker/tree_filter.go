package picker

import (
	"sort"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"github.com/joshmedeski/sesh/v2/agentstatus"
	"github.com/joshmedeski/sesh/v2/sessiontree"
	"github.com/sahilm/fuzzy"
)

// agentRow contains conversation metadata; a nil status means unavailable,
// never idle. A missing directory is not replaced with the pane's working path.
type agentRow struct {
	status    agentstatus.Status
	directory string
}

type treeRow struct {
	key, label string
	selection  TreeSelection
	agent      *agentRow
	editor     *sessiontree.Editor
}

// buildNeovimRows lists editors independently of agent/session suppression.
func buildNeovimRows(data TreeData) []treeRow {
	var rows []treeRow
	for _, session := range data.Topology.Sessions {
		for _, window := range session.Windows {
			for _, pane := range window.Panes {
				if pane.Editor == nil {
					continue
				}
				rows = append(rows, treeRow{
					key:       session.ID + "/" + window.ID + "/" + pane.ID,
					label:     safeTreeText(session.Name),
					selection: TreeLiveSelection{Target: sessiontree.PaneTarget{Session: session.ID, Window: window.ID, Pane: pane.ID}},
					editor:    &sessiontree.Editor{Directory: safeTreeText(pane.Editor.Directory)},
				})
			}
		}
	}
	return rows
}

func safeTreeText(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(text))
}

func buildTreeRows(data TreeData) []treeRow {
	rows := []treeRow{}
	sessions := []treeRow{}
	for _, session := range data.Topology.Sessions {
		if !sessionHasOpenCode(session, data.Statuses) {
			sessions = append(sessions, treeRow{key: session.ID, label: safeTreeText(session.Name), selection: TreeLiveSelection{Target: sessiontree.SessionTarget{Session: session.ID}}})
			continue
		}
		for _, window := range session.Windows {
			for _, pane := range window.Panes {
				status := data.Statuses[pane.ID]
				if !paneHasOpenCode(pane, status) {
					continue
				}
				title, directory := "OpenCode (title unavailable)", ""
				if status.Status != nil {
					title = status.Title
					if title == "" {
						title = status.Conversation
					}
					if title == "" {
						title = "OpenCode (title unavailable)"
					}
					directory = status.Directory
				}
				rows = append(rows, treeRow{
					key:       session.ID + "/" + window.ID + "/" + pane.ID,
					label:     safeTreeText(session.Name) + ": " + safeTreeText(title),
					selection: TreeLiveSelection{Target: sessiontree.PaneTarget{Session: session.ID, Window: window.ID, Pane: pane.ID}},
					agent:     &agentRow{status: status.Status, directory: safeTreeText(directory)},
				})
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return agentStatusPriority(rows[i].agent.status) < agentStatusPriority(rows[j].agent.status)
	})
	rows = append(rows, sessions...)
	for _, key := range data.Entries.OrderedIndex {
		entry, exists := data.Entries.Directory[key]
		if !exists || entry.Src == "tmux" {
			continue
		}
		rows = append(rows, treeRow{key: "entry:" + entry.Src + ":" + key, label: "[" + safeTreeText(entry.Src) + "] " + safeTreeText(entry.Name), selection: TreeNameSelection{Name: entry.Name}})
	}
	return rows
}

// agentStatusPriority puts actionable agents first; idle and unavailable share
// the final agent group without treating missing status as idle.
func agentStatusPriority(status agentstatus.Status) int {
	switch status := status.(type) {
	case agentstatus.Finished:
		if status.Read {
			return 3
		}
		return 0
	case agentstatus.Attention:
		return 1
	case agentstatus.Working:
		return 2
	default:
		return 4
	}
}

// paneHasOpenCode keeps agent rows and agent-free session rows mutually exclusive.
func paneHasOpenCode(pane sessiontree.Pane, status agentstatus.Snapshot) bool {
	return status.Status != nil || strings.Contains(strings.ToLower(pane.Command), "opencode")
}

func sessionHasOpenCode(session sessiontree.Session, statuses map[string]agentstatus.Snapshot) bool {
	for _, window := range session.Windows {
		for _, pane := range window.Panes {
			if paneHasOpenCode(pane, statuses[pane.ID]) {
				return true
			}
		}
	}
	return false
}

func filterTreeRows(rows []treeRow, query string) []treeRow {
	if query == "" {
		return rows
	}
	labels := make([]string, len(rows))
	for i, row := range rows {
		labels[i] = row.label
		if row.editor != nil {
			labels[i] += " " + row.editor.Directory
		}
		if row.agent != nil {
			indicator, _ := agentIndicator(row.agent.status)
			labels[i] += " " + row.agent.directory + " " + indicator
			if row.agent.status != nil {
				labels[i] += " " + row.agent.status.Label()
			}
		}
	}
	matches := rankMatches(fuzzy.FindNoSort(query, labels))
	filtered := make([]treeRow, 0, len(matches))
	for _, match := range matches {
		filtered = append(filtered, rows[match.Index])
	}
	return filtered
}
