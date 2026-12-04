package rex

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/joshmedeski/sesh/v2/agentstatus"
)

var errHistoryUncertain = errors.New("previous Rex session is uncertain; select a session explicitly to restart history")

// historyPane identifies a real terminal to restore, independent of disposable picker focus.
type historyPane struct {
	Session string `json:"session"`
	Window  string `json:"window"`
	Block   string `json:"block"`
}

func (p historyPane) valid() bool {
	return validRexID(p.Session, "session:") && validRexID(p.Window, "window:") && validRexID(p.Block, "block:")
}

func validRexID(value, prefix string) bool {
	return strings.HasPrefix(value, prefix) && len(value) > len(prefix) && !strings.ContainsAny(value, " \t\r\n\x00")
}

// historyEntry is committed only after a successful cross-session navigation.
type historyEntry struct {
	Current  string      `json:"current"`
	Previous historyPane `json:"previous"`
}

// historyStore isolates navigation transactions by server lifetime and originating app.
type historyStore struct {
	path, server, client string
}

// historyRecord is the untrusted disk format; pending records contain no usable history.
type historyRecord struct {
	Version int           `json:"version"`
	Server  string        `json:"server"`
	Client  string        `json:"client"`
	State   string        `json:"state"`
	Entry   *historyEntry `json:"entry,omitempty"`
}

func newHistoryStore(server, client string) (*historyStore, error) {
	state, err := agentstatus.DefaultDirectory()
	if err != nil {
		return nil, err
	}
	directory := filepath.Join(filepath.Dir(state), "rex")
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	return &historyStore{
		path:   filepath.Join(directory, agentstatus.Filename(server, "history:"+client)),
		server: server, client: client,
	}, nil
}

func (s *historyStore) lock() (func(), error) {
	path := s.path + ".lock"
	if err := os.Mkdir(path, 0700); err != nil {
		return nil, fmt.Errorf("Rex navigation may be in progress; inspect lock %s before retrying: %w", path, err)
	}
	return func() { os.Remove(path) }, nil
}

func (s *historyStore) load() (*historyEntry, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var record historyRecord
	if err := json.Unmarshal(data, &record); err != nil || record.Version != 1 ||
		record.Server != s.server || record.Client != s.client {
		return nil, fmt.Errorf("invalid Rex session history: %s", s.path)
	}
	if record.State == "pending" && record.Entry == nil {
		return nil, errHistoryUncertain
	}
	if record.State != "ready" || record.Entry == nil || !record.Entry.Previous.valid() ||
		!validRexID(record.Entry.Current, "session:") || record.Entry.Current == record.Entry.Previous.Session {
		return nil, fmt.Errorf("invalid Rex session history: %s", s.path)
	}
	return record.Entry, nil
}

// save(nil) invalidates old history before navigation, including when its result is lost.
func (s *historyStore) save(entry *historyEntry) error {
	record := historyRecord{Version: 1, Server: s.server, Client: s.client, State: "pending"}
	if entry != nil {
		record.State, record.Entry = "ready", entry
	}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(s.path), ".history-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), s.path)
}
