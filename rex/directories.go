package rex

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/joshmedeski/sesh/v2/agentstatus"
	"github.com/joshmedeski/sesh/v2/sessiontree"
)

// CanonicalDirectory validates a local directory before Rex can silently fall back to home.
func CanonicalDirectory(path string) (string, error) {
	if strings.HasPrefix(path, "file:") {
		u, err := url.Parse(path)
		if err != nil || (u.Host != "" && u.Host != "localhost") || u.RawQuery != "" || u.Fragment != "" {
			return "", fmt.Errorf("directory must be a local file URL")
		}
		path = u.Path
	}
	if path == "" {
		return "", fmt.Errorf("missing directory")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || (runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0) {
		return "", fmt.Errorf("directory is not accessible: %s", path)
	}
	dir, err := os.Open(path)
	if err != nil {
		return "", err
	}
	if err := dir.Close(); err != nil {
		return "", err
	}
	return path, nil
}

type directoryRecord struct {
	Session string `json:"session,omitempty"`
	Pending bool   `json:"pending,omitempty"`
}

type directoryRegistry struct {
	Version     int                        `json:"version"`
	Server      string                     `json:"server"`
	Directories map[string]directoryRecord `json:"directories"`
}

func saveDirectories(path string, registry directoryRegistry) error {
	data, err := json.Marshal(registry)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".directories-")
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
	return os.Rename(file.Name(), path)
}

type shellOptions struct {
	Cwd         string   `json:"cwd,omitempty"`
	Shell       string   `json:"shell,omitempty"`
	Command     []string `json:"command,omitempty"`
	Interactive bool     `json:"interactive,omitempty"`
}

type shellBlock struct {
	Flavor  string       `json:"flavor"`
	Options shellOptions `json:"options"`
	Label   string       `json:"label,omitempty"`
}

type shellLayout struct {
	Block shellBlock `json:"block"`
}

type initialWindow struct {
	Layout shellLayout `json:"layout"`
}

type createRequest struct {
	Label   string          `json:"label"`
	Windows []initialWindow `json:"initial_windows"`
}

// ConnectDirectory reuses canonical paths and serializes session creation across processes.
func (b *Backend) ConnectDirectory(path string) error {
	return b.connectDirectory(path, b.Focus)
}

// connectDirectory retains creation locking while allowing tracked navigation after resolution.
func (b *Backend) connectDirectory(path string, focus func(sessiontree.Target) error) error {
	canonical, err := CanonicalDirectory(path)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(b.client, "client:") {
		return fmt.Errorf("missing originating Rex app")
	}
	server, err := b.ServerIdentity()
	if err != nil {
		return err
	}
	state, err := agentstatus.DefaultDirectory()
	if err != nil {
		return err
	}
	directory := filepath.Join(filepath.Dir(state), "rex")
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	registryPath := filepath.Join(directory, agentstatus.Filename(server, "directories"))
	lock := registryPath + ".lock"
	if err := os.Mkdir(lock, 0700); err != nil {
		return fmt.Errorf("another Rex directory connection may be in progress: %w", err)
	}
	defer os.Remove(lock)
	// Take a fresh inventory inside the creation lock.
	snapshot, err := b.snapshot(snapshotDirectories)
	if err != nil {
		return err
	}
	if snapshot.Server != server {
		return fmt.Errorf("Rex server restarted during directory lookup")
	}
	registry := directoryRegistry{Version: 1, Server: snapshot.Server, Directories: map[string]directoryRecord{}}
	data, err := os.ReadFile(registryPath)
	if err == nil {
		if err := json.Unmarshal(data, &registry); err != nil || registry.Version != 1 || registry.Server != snapshot.Server || registry.Directories == nil {
			return fmt.Errorf("invalid Rex directory registry: %s", registryPath)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	live := map[string]bool{}
	for _, session := range snapshot.Sessions {
		live[session.ID] = true
	}
	sessionID := ""
	if record := registry.Directories[canonical]; live[record.Session] {
		sessionID = record.Session
	}
	matches := map[string]bool{}
	if sessionID == "" {
		for _, session := range snapshot.Sessions {
			for _, window := range session.Windows {
				for _, pane := range window.Panes {
					observed, err := CanonicalDirectory(pane.Path)
					if err == nil && observed == canonical {
						matches[session.ID] = true
					}
				}
			}
		}
		if len(matches) > 1 {
			return fmt.Errorf("multiple Rex sessions use this directory; select a session from the live list")
		}
		for id := range matches {
			sessionID = id
		}
	}
	if sessionID == "" {
		if registry.Directories[canonical].Pending {
			return fmt.Errorf("previous Rex creation is uncertain; inspect sessions and registry %s before retrying", registryPath)
		}
		canonical, err = CanonicalDirectory(canonical)
		if err != nil {
			return err
		}
		label := filepath.Base(canonical)
		for _, session := range snapshot.Sessions {
			if session.Name == label {
				label += "-" + agentstatus.Filename(canonical, "")[:6]
				break
			}
		}
		readyFile, err := os.CreateTemp(directory, ".shell-startup-")
		if err != nil {
			return err
		}
		ready := readyFile.Name()
		if err := readyFile.Close(); err != nil {
			os.Remove(ready)
			return err
		}
		defer os.Remove(ready)
		loginShell := os.Getenv("SHELL")
		if loginShell == "" {
			loginShell = "/bin/sh"
		}
		args, err := json.Marshal(createRequest{
			Label: label,
			Windows: []initialWindow{{Layout: shellLayout{Block: shellBlock{
				Flavor: "com.superlogical.terminal.shell", Options: strictShellOptions(canonical, ready, loginShell),
			}}}},
		})
		if err != nil {
			return err
		}
		registry.Directories[canonical] = directoryRecord{Pending: true}
		if err := saveDirectories(registryPath, registry); err != nil {
			return err
		}
		result, err := b.rawCall("session.create", string(args))
		if err != nil {
			return err
		}
		var created struct {
			Session string `json:"session_id"`
		}
		if err := json.Unmarshal(result, &created); err != nil || !strings.HasPrefix(created.Session, "session:") {
			return fmt.Errorf("uncertain Rex session creation; reopen the live list before retrying")
		}
		sessionID = created.Session
		if startupErr := waitShellReady(ready); startupErr != nil {
			if _, cleanupErr := b.call("session.destroy", request{Session: sessionID}); cleanupErr != nil {
				return fmt.Errorf("%v; could not clean up new session: %w", startupErr, cleanupErr)
			}
			delete(registry.Directories, canonical)
			if err := saveDirectories(registryPath, registry); err != nil {
				return err
			}
			return startupErr
		}
	}
	registry.Directories[canonical] = directoryRecord{Session: sessionID}
	if err := saveDirectories(registryPath, registry); err != nil {
		return err
	}
	return focus(sessiontree.SessionTarget{Session: sessionID})
}
