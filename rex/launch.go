package rex

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/joshmedeski/sesh/v2/agentstatus"
)

// Launch hosts the picker in a floating terminal with a lease covering startup.
func (b *Backend) Launch(origin, executable string) error {
	if !strings.HasPrefix(b.client, "client:") || executable == "" {
		return fmt.Errorf("missing originating Rex client or picker executable")
	}
	identity, err := b.ServerIdentity()
	if err != nil {
		return err
	}
	data, err := b.sh.CmdCapture(b.bin, "-S", b.server, "block", "inspect", "-s", origin, origin, "--json")
	if err != nil {
		return fmt.Errorf("inspect originating Rex pane: %w", err)
	}
	var placement struct {
		Session string `json:"session_id"`
		Block   struct {
			ID     string `json:"block_id"`
			Window string `json:"window_id"`
		} `json:"block"`
	}
	if err := json.Unmarshal([]byte(data), &placement); err != nil ||
		placement.Block.ID != origin || !strings.HasPrefix(origin, "block:") ||
		!strings.HasPrefix(placement.Session, "session:") || !strings.HasPrefix(placement.Block.Window, "window:") {
		return fmt.Errorf("originating Rex pane unavailable")
	}
	sessionID, windowID := placement.Session, placement.Block.Window
	directory, err := agentstatus.DefaultDirectory()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	lock := filepath.Join(directory, "launch-"+agentstatus.Filename(identity, origin))
	if err := os.Mkdir(lock, 0700); err != nil {
		return fmt.Errorf("Rex picker is already starting: %w", err)
	}
	defer os.Remove(lock)
	viewData, err := b.call("session.view", request{Session: sessionID})
	if err != nil {
		return err
	}
	view, err := decodeView(viewData, sessionID)
	if err != nil {
		return err
	}
	marker := "sesh-picker:" + origin
	originPresent := false
	for _, window := range view.Windows {
		for _, layer := range window.Layers {
			for _, block := range layer.Blocks {
				if window.ID == windowID && block.ID == origin && !strings.HasPrefix(block.Label, "sesh-picker:") {
					originPresent = true
				}
				if block.Label == marker {
					_, err := b.call("session.focus_block", request{Session: sessionID, Block: block.ID})
					return err
				}
			}
		}
	}
	if !originPresent {
		return fmt.Errorf("originating Rex pane disappeared or moved")
	}
	lease, stop, err := agentstatus.StartPickerWithPath(directory, identity)
	if err != nil {
		return err
	}
	defer stop()
	defer os.Remove(lease + ".ready")
	args, err := json.Marshal(struct {
		Session string      `json:"session_id"`
		Window  string      `json:"window_id"`
		Bounds  [4]float64  `json:"bounds"`
		Focus   bool        `json:"focus"`
		Layout  shellLayout `json:"layout"`
	}{
		Session: sessionID, Window: windowID, Bounds: [4]float64{0.18, 0.25, 0.64, 0.5}, Focus: true,
		Layout: shellLayout{Block: shellBlock{
			Flavor: "com.superlogical.terminal.shell", Label: marker,
			Options: shellOptions{Command: []string{
				executable, "picker", "--rex", "--client", b.client, "--origin", origin,
				"--rex-binary", b.bin, "--rex-server", b.server, "--startup-lease", lease,
			}},
		}},
	})
	if err != nil {
		return err
	}
	layerData, err := b.rawCall("session.new_layer", string(args))
	if err != nil {
		return err
	}
	var created struct {
		Layer string `json:"layer_id"`
	}
	if err := json.Unmarshal(layerData, &created); err != nil || !strings.HasPrefix(created.Layer, "layer:") {
		return fmt.Errorf("uncertain Rex picker launch; inspect the session before retrying")
	}
	ticker, timeout := time.NewTicker(20*time.Millisecond), time.NewTimer(8*time.Second)
	defer ticker.Stop()
	defer timeout.Stop()
	for {
		if info, err := os.Lstat(lease + ".ready"); err == nil && info.Mode().IsRegular() {
			return nil
		}
		select {
		case <-ticker.C:
		case <-timeout.C:
			cleanup, err := json.Marshal(struct {
				Session string `json:"session_id"`
				Layer   string `json:"layer_id"`
			}{sessionID, created.Layer})
			if err == nil {
				_, _ = b.rawCall("session.close_layer", string(cleanup))
			}
			return fmt.Errorf("Rex picker startup timed out")
		}
	}
}
