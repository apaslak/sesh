package rex

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/joshmedeski/sesh/v2/sessiontree"
)

// Navigation shares explicit per-app history between picker selections and session hotkeys.
type Navigation struct {
	backend          *Backend
	origin, identity string
}

func NewNavigation(backend *Backend, origin string) (*Navigation, error) {
	if backend == nil || !validRexID(backend.client, "client:") {
		return nil, fmt.Errorf("missing originating Rex app")
	}
	if _, err := backend.originPane(origin); err != nil {
		return nil, err
	}
	identity, err := backend.ServerIdentity()
	if err != nil {
		return nil, err
	}
	return &Navigation{backend: backend, origin: origin, identity: identity}, nil
}

func (b *Backend) originPane(origin string) (historyPane, error) {
	if !validRexID(origin, "block:") {
		return historyPane{}, fmt.Errorf("missing originating Rex pane")
	}
	data, err := b.sh.CmdCapture(b.bin, "-S", b.server, "block", "inspect", "-s", origin, origin, "--json")
	if err != nil {
		return historyPane{}, fmt.Errorf("inspect originating Rex pane: %w", err)
	}
	var placement struct {
		Session string `json:"session_id"`
		Block   struct {
			ID     string `json:"block_id"`
			Window string `json:"window_id"`
			Label  string `json:"label"`
		} `json:"block"`
	}
	if err := json.Unmarshal([]byte(data), &placement); err != nil {
		return historyPane{}, fmt.Errorf("invalid originating Rex pane")
	}
	pane := historyPane{Session: placement.Session, Window: placement.Block.Window, Block: placement.Block.ID}
	if !pane.valid() || pane.Block != origin || strings.HasPrefix(placement.Block.Label, "sesh-picker:") {
		return historyPane{}, fmt.Errorf("invalid originating Rex pane")
	}
	return pane, nil
}

// Focus records the real pane left behind only after successful cross-session navigation.
func (n *Navigation) Focus(target sessiontree.Target) error {
	return n.withHistoryLock(func(store *historyStore) error { return n.focusLocked(store, target) })
}

func (n *Navigation) focusLocked(store *historyStore, target sessiontree.Target) error {
	return n.navigateLocked(store, func(historyPane, *historyEntry) (sessiontree.Target, error) { return target, nil })
}

// FocusFromPicker returns all navigation/history failures to the error-bearing picker.
func (n *Navigation) FocusFromPicker(target sessiontree.Target, pickerBlock string) error {
	return n.fromPicker(pickerBlock, func(store *historyStore) error { return n.focusLocked(store, target) })
}

// ConnectDirectory shares history for both newly created and reused directory sessions.
func (n *Navigation) ConnectDirectory(path string) error {
	return n.withHistoryLock(func(store *historyStore) error { return n.connectDirectoryLocked(store, path) })
}

func (n *Navigation) connectDirectoryLocked(store *historyStore, path string) error {
	return n.backend.connectDirectory(path, func(target sessiontree.Target) error { return n.focusLocked(store, target) })
}

// ConnectDirectoryFromPicker keeps directory and history errors visible after app navigation.
func (n *Navigation) ConnectDirectoryFromPicker(path, pickerBlock string) error {
	return n.fromPicker(pickerBlock, func(store *historyStore) error { return n.connectDirectoryLocked(store, path) })
}

func (n *Navigation) fromPicker(pickerBlock string, navigate func(*historyStore) error) error {
	return n.withHistoryLock(func(store *historyStore) error {
		restore, err := n.backend.pickerRestorer(pickerBlock)
		if err != nil {
			return err
		}
		if err := navigate(store); err != nil {
			return errors.Join(err, restore())
		}
		return nil
	})
}

// Previous toggles exact real panes; absent, uncertain or untracked history never guesses.
func (n *Navigation) Previous() error {
	return n.withHistoryLock(func(store *historyStore) error {
		return n.navigateLocked(store, func(origin historyPane, entry *historyEntry) (sessiontree.Target, error) {
			if entry == nil {
				return nil, fmt.Errorf("previous session unavailable: missing or uncertain history")
			}
			if entry.Current != origin.Session {
				return nil, fmt.Errorf("current Rex session is untracked; select a session explicitly to restart history")
			}
			return sessiontree.PaneTarget{Session: entry.Previous.Session, Window: entry.Previous.Window, Pane: entry.Previous.Block}, nil
		})
	})
}

// withHistoryLock serializes every app-side effect, including picker restoration on failure.
// Directory navigation takes this lock before its creation lock, never in the opposite order.
func (n *Navigation) withHistoryLock(navigate func(*historyStore) error) error {
	store, err := newHistoryStore(n.identity, n.backend.client)
	if err != nil {
		return err
	}
	unlock, err := store.lock()
	if err != nil {
		return err
	}
	defer unlock()
	return navigate(store)
}

// navigateLocked requires the caller to hold the app's history lock through error restoration.
func (n *Navigation) navigateLocked(store *historyStore, resolve func(historyPane, *historyEntry) (sessiontree.Target, error)) error {
	identity, err := n.backend.ServerIdentity()
	if err != nil {
		return err
	}
	if identity != n.identity {
		return fmt.Errorf("Rex server restarted; retry navigation")
	}
	origin, err := n.backend.originPane(n.origin)
	if err != nil {
		return err
	}
	prior, loadErr := store.load()
	if loadErr != nil && !errors.Is(loadErr, errHistoryUncertain) {
		return loadErr
	}
	target, err := resolve(origin, prior)
	if err != nil {
		return err
	}
	var destination string
	switch target := target.(type) {
	case sessiontree.SessionTarget:
		destination = target.Session
	case sessiontree.WindowTarget:
		destination = target.Session
	case sessiontree.PaneTarget:
		destination = target.Session
	default:
		return fmt.Errorf("missing Rex target")
	}
	if !validRexID(destination, "session:") {
		return fmt.Errorf("invalid Rex target session")
	}
	if destination == origin.Session {
		return n.backend.Focus(target)
	}
	if err := store.save(nil); err != nil {
		return fmt.Errorf("prepare Rex history: %w", err)
	}
	if err := n.backend.Focus(target); err != nil {
		var attempted *selectionError
		if !errors.As(err, &attempted) && loadErr == nil {
			if prior != nil {
				err = errors.Join(err, store.save(prior))
			} else {
				err = errors.Join(err, os.Remove(store.path))
			}
		}
		return err
	}
	identity, err = n.backend.ServerIdentity()
	if err != nil {
		return err
	}
	if identity != n.identity {
		return fmt.Errorf("Rex server restarted during navigation; history remains uncertain")
	}
	if err := store.save(&historyEntry{Current: destination, Previous: origin}); err != nil {
		return fmt.Errorf("Rex navigation succeeded but history could not be saved: %w", err)
	}
	return nil
}

// selectionError marks a navigation attempt whose app-side effects may already have happened.
type selectionError struct{ err error }

func (e *selectionError) Error() string { return e.err.Error() }
func (e *selectionError) Unwrap() error { return e.err }
