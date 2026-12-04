package picker

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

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
	// fields separates session names and conversation titles for search scoring.
	// Rows without explicit fields search their label.
	fields    []string
	selection TreeSelection
	agent     *agentRow
	editor    *sessiontree.Editor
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
					fields:    []string{safeTreeText(session.Name), safeTreeText(title)},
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

// treeMatchTier favors literal field matches, then fuzzy field matches, before
// falling back to letters spread across the combined display metadata.
type treeMatchTier uint8

const (
	treeLiteralMatch treeMatchTier = iota
	treeFuzzyMatch
	treeCombinedMatch
)

// containsFold finds a contiguous rune sequence using the fuzzy matcher's
// Unicode simple case folding, including equivalent runes with different sizes.
func containsFold(text, query string) bool {
	end := 0
	for range query {
		if end == len(text) {
			return false
		}
		_, size := utf8.DecodeRuneInString(text[end:])
		end += size
	}
	for start := range text {
		if strings.EqualFold(text[start:end], query) {
			return true
		}
		if end == len(text) {
			break
		}
		_, size := utf8.DecodeRuneInString(text[end:])
		end += size
	}
	return query == ""
}

func filterTreeRows(rows []treeRow, query string) []treeRow {
	if query == "" {
		return rows
	}
	var labels []string
	var candidates []struct {
		row  int
		tier treeMatchTier
	}
	add := func(label string, row int, tier treeMatchTier) {
		labels = append(labels, label)
		candidates = append(candidates, struct {
			row  int
			tier treeMatchTier
		}{row: row, tier: tier})
	}
	for i, row := range rows {
		fields := make([]string, 0, 6)
		if len(row.fields) == 0 {
			fields = append(fields, row.label)
		} else {
			fields = append(fields, row.fields...)
		}
		combined := row.label
		if row.editor != nil {
			fields = append(fields, row.editor.Directory)
			combined += " " + row.editor.Directory
		}
		if row.agent != nil {
			indicator, _ := agentIndicator(row.agent.status)
			fields = append(fields, row.agent.directory, indicator)
			combined += " " + row.agent.directory + " " + indicator
			if row.agent.status != nil {
				fields = append(fields, row.agent.status.Label())
				combined += " " + row.agent.status.Label()
			}
		}
		for _, field := range fields {
			tier := treeFuzzyMatch
			if containsFold(field, query) {
				tier = treeLiteralMatch
			}
			add(field, i, tier)
		}
		if len(fields) > 1 {
			add(combined, i, treeCombinedMatch)
		}
	}
	matches := rankMatches(fuzzy.FindNoSort(query, labels))
	sort.SliceStable(matches, func(i, j int) bool {
		return candidates[matches[i].Index].tier < candidates[matches[j].Index].tier
	})
	filtered := make([]treeRow, 0, min(len(rows), len(matches)))
	seen := make([]bool, len(rows))
	for _, match := range matches {
		index := candidates[match.Index].row
		if !seen[index] {
			filtered = append(filtered, rows[index])
			seen[index] = true
		}
	}
	return filtered
}
