// Package rex integrates the live agent picker with a local Rex server.
package rex

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/joshmedeski/sesh/v2/sessiontree"
	"github.com/joshmedeski/sesh/v2/shell"
)

// Backend uses explicit server and originating client identities for every operation.
type Backend struct {
	sh                  shell.Shell
	bin, server, client string
}

func NewBackend(sh shell.Shell, binary, server, client string) *Backend {
	return &Backend{sh: sh, bin: binary, server: server, client: client}
}

func (b *Backend) rawCall(method, args string) ([]byte, error) {
	if b.bin == "" || !strings.HasPrefix(b.server, "unix://") {
		return nil, fmt.Errorf("Rex picker requires an explicit binary and local Unix server")
	}
	output, err := b.sh.CmdCapture(b.bin, "-S", b.server, "api", "call", method, args)
	if err != nil {
		return nil, fmt.Errorf("Rex %s: %w", method, err)
	}
	return []byte(output), nil
}

func (b *Backend) call(method string, args request) ([]byte, error) {
	data, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	return b.rawCall(method, string(data))
}

// ServerIdentity obtains the lease namespace without scanning sessions or processes.
func (b *Backend) ServerIdentity() (string, error) {
	data, err := b.call("server.status", request{})
	if err != nil {
		return "", err
	}
	var status statusResult
	if err := json.Unmarshal(data, &status); err != nil || status.InstanceID == "" {
		return "", fmt.Errorf("invalid Rex server identity")
	}
	return "rex:" + status.InstanceID, nil
}

// Snapshot lists placed panes only, retaining plain and agent-bearing sessions.
func (b *Backend) Snapshot() (sessiontree.Snapshot, error) {
	return b.snapshot(snapshotSessions)
}

// EditorSnapshot requires complete process discovery without requiring shell directories.
func (b *Backend) EditorSnapshot() (sessiontree.Snapshot, error) {
	return b.snapshot(snapshotEditors)
}

// snapshotMode selects the completeness needed by each inventory consumer.
type snapshotMode uint8

const (
	snapshotSessions snapshotMode = iota
	snapshotDirectories
	snapshotEditors
)

// snapshot preserves tolerant session listing while validating stricter consumers.
func (b *Backend) snapshot(mode snapshotMode) (sessiontree.Snapshot, error) {
	requireDirectories := mode == snapshotDirectories
	var snapshot sessiontree.Snapshot
	inventory, err := b.inventory()
	if err != nil {
		return snapshot, err
	}
	status := inventory.Status
	if status.InstanceID == "" {
		return snapshot, fmt.Errorf("invalid Rex server identity")
	}
	snapshot.Server = "rex:" + status.InstanceID
	listed := inventory.List
	if listed.Sessions == nil {
		return snapshot, fmt.Errorf("invalid Rex session list")
	}
	for _, item := range listed.Sessions {
		if !strings.HasPrefix(item.ID, "session:") {
			return snapshot, fmt.Errorf("invalid Rex session ID")
		}
		view, err := decodeView(inventory.Views[item.ID], item.ID)
		if err != nil {
			return snapshot, err
		}
		session := sessiontree.Session{ID: item.ID, Name: item.Label}
		for wi, w := range view.Windows {
			if !strings.HasPrefix(w.ID, "window:") {
				return snapshot, fmt.Errorf("invalid Rex window ID")
			}
			window := sessiontree.Window{ID: w.ID, Name: w.Label, Index: wi, Active: w.ID == view.ActiveWindow}
			for _, layer := range w.Layers {
				for _, block := range layer.Blocks {
					if strings.HasPrefix(block.Label, "sesh-picker:") {
						continue
					}
					if !strings.HasPrefix(block.ID, "block:") {
						return snapshot, fmt.Errorf("invalid Rex block ID")
					}
					pane := sessiontree.Pane{ID: block.ID, Title: block.Label, Index: len(window.Panes), Active: block.ID == w.Focused}
					if block.Creator == "com.superlogical.terminal" {
						response := inventory.Processes[block.ID]
						var process processResult
						var processErr error
						if response.Error != "" {
							processErr = errors.New(response.Error)
						} else {
							processErr = json.Unmarshal(response.Data, &process)
						}
						if processErr == nil && (len(process.LastExit) == 0 || (process.Foreground == nil && string(process.LastExit) == "null")) {
							processErr = fmt.Errorf("process inventory unavailable")
						}
						if processErr == nil && process.Foreground != nil && process.Foreground.Name == "" {
							processErr = fmt.Errorf("foreground process identity unavailable")
						}
						if mode == snapshotEditors && processErr != nil {
							return snapshot, fmt.Errorf("editor discovery for %s: %w", block.ID, processErr)
						}
						local := status.HostID != "" && block.HostID == status.HostID
						if requireDirectories && !local && (status.HostID == "" || block.HostID == "") {
							return snapshot, fmt.Errorf("directory observation lacks host identity")
						}
						if requireDirectories && local && processErr != nil {
							return snapshot, fmt.Errorf("directory observation for %s: %w", block.ID, processErr)
						}
						if processErr == nil && process.Foreground != nil {
							pane.Command = process.Foreground.Name + " " + process.Foreground.Script
							if filepath.Base(process.Foreground.Name) == "nvim" {
								pane.Editor = &sessiontree.Editor{Directory: process.Foreground.Cwd}
							}
							if local {
								path, shell := owningShellDirectory(process)
								if requireDirectories && !shell {
									return snapshot, fmt.Errorf("directory observation lacks owning shell ancestry")
								}
								if requireDirectories && shell && path == "" {
									return snapshot, fmt.Errorf("directory observation lacks shell cwd")
								}
								pane.Path = path
							}
						}
					}
					window.Panes = append(window.Panes, pane)
				}
			}
			session.Windows = append(session.Windows, window)
		}
		snapshot.Sessions = append(snapshot.Sessions, session)
	}
	return snapshot, nil
}

// owningShellDirectory ignores command/subshell cwd and follows ancestry toward the terminal owner.
func owningShellDirectory(process processResult) (string, bool) {
	path, found := "", false
	consider := func(info processInfo) {
		switch strings.TrimPrefix(filepath.Base(info.Name), "-") {
		case "sh", "bash", "zsh", "fish", "dash", "ksh", "mksh", "csh", "tcsh", "nu", "xonsh":
			path, found = info.Cwd, true
		}
	}
	if process.Foreground != nil {
		consider(*process.Foreground)
	}
	for _, ancestor := range process.Ancestors {
		consider(ancestor)
	}
	if process.Child != nil {
		consider(*process.Child)
	}
	return path, found
}

// FinishPicker restores the originating pane on cancellation, never after navigation.
func (b *Backend) FinishPicker(origin string, selected bool, pickerErr error) error {
	if selected {
		return pickerErr
	}
	if !strings.HasPrefix(origin, "block:") {
		return errors.Join(pickerErr, fmt.Errorf("missing originating Rex pane"))
	}
	_, err := b.sh.CmdCapture(b.bin, "-S", b.server, "focus", "-s", origin, origin)
	if err != nil {
		return errors.Join(pickerErr, fmt.Errorf("restore originating Rex pane: %w", err))
	}
	return pickerErr
}

// Focus validates a stable target before asking only the originating app to navigate.
func (b *Backend) Focus(target sessiontree.Target) error {
	return b.focus(target, nil)
}

// FocusFromPicker returns to the picker when exact-pane navigation partially succeeds.
func (b *Backend) FocusFromPicker(target sessiontree.Target, pickerBlock string) error {
	restore, err := b.pickerRestorer(pickerBlock)
	if err != nil {
		return err
	}
	return b.focus(target, restore)
}

// pickerRestorer captures where navigation errors must remain visible.
func (b *Backend) pickerRestorer(pickerBlock string) (func() error, error) {
	if !strings.HasPrefix(pickerBlock, "block:") {
		return nil, fmt.Errorf("missing Rex picker pane")
	}
	data, err := b.sh.CmdCapture(b.bin, "-S", b.server, "block", "inspect", "-s", pickerBlock, pickerBlock, "--json")
	if err != nil {
		return nil, fmt.Errorf("locate Rex picker: %w", err)
	}
	var placement struct {
		Session string `json:"session_id"`
		Block   struct {
			ID     string `json:"block_id"`
			Window string `json:"window_id"`
		} `json:"block"`
	}
	if err := json.Unmarshal([]byte(data), &placement); err != nil ||
		placement.Block.ID != pickerBlock || !strings.HasPrefix(placement.Session, "session:") ||
		!strings.HasPrefix(placement.Block.Window, "window:") {
		return nil, fmt.Errorf("invalid Rex picker placement")
	}
	return func() error {
		_, err := b.sh.CmdCapture(b.bin, "-S", b.server, "-C", b.client, "do", "session.select",
			"session_id="+placement.Session, "window_id="+placement.Block.Window)
		if err != nil {
			return fmt.Errorf("return to Rex picker: %w", err)
		}
		return nil
	}, nil
}

func (b *Backend) focus(target sessiontree.Target, restore func() error) error {
	if !strings.HasPrefix(b.client, "client:") {
		return fmt.Errorf("missing originating Rex app")
	}
	snapshot, err := b.Snapshot()
	if err != nil {
		return err
	}
	var sessionID, windowID, blockID string
	switch target := target.(type) {
	case sessiontree.SessionTarget:
		sessionID = target.Session
	case sessiontree.WindowTarget:
		sessionID, windowID = target.Session, target.Window
	case sessiontree.PaneTarget:
		sessionID, windowID, blockID = target.Session, target.Window, target.Pane
	default:
		return fmt.Errorf("missing Rex target")
	}
	found := false
	for _, session := range snapshot.Sessions {
		if session.ID != sessionID {
			continue
		}
		if windowID == "" {
			found = true
		}
		for _, window := range session.Windows {
			if window.ID != windowID {
				continue
			}
			if blockID == "" {
				found = true
			}
			for _, pane := range window.Panes {
				if pane.ID == blockID {
					found = true
				}
			}
		}
	}
	if !found {
		return fmt.Errorf("Rex target disappeared or moved; reopen the picker")
	}
	args := []string{"-S", b.server, "-C", b.client, "do", "session.select", "session_id=" + sessionID}
	if windowID != "" {
		args = append(args, "window_id="+windowID)
	}
	if _, err := b.sh.CmdCapture(b.bin, args...); err != nil {
		return &selectionError{err: fmt.Errorf("select Rex session: %w", err)}
	}
	if blockID != "" {
		_, err = b.call("session.focus_block", request{Session: sessionID, Block: blockID})
		if err != nil {
			err = &selectionError{err: err}
		}
		if err != nil && restore != nil {
			return errors.Join(err, restore())
		}
	}
	return err
}
