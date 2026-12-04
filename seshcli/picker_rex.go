package seshcli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/joshmedeski/sesh/v2/agentstatus"
	"github.com/joshmedeski/sesh/v2/picker"
	"github.com/joshmedeski/sesh/v2/rex"
	"github.com/spf13/cobra"
)

func runRexPicker(cmd *cobra.Command, base *BaseDeps) error {
	client, _ := cmd.Flags().GetString("client")
	if !strings.HasPrefix(client, "client:") {
		return fmt.Errorf("missing originating Rex client; pass --client from the Rex action")
	}
	origin, _ := cmd.Flags().GetString("origin")
	if !strings.HasPrefix(origin, "block:") {
		return fmt.Errorf("missing originating Rex pane")
	}
	server, _ := cmd.Flags().GetString("rex-server")
	if server == "" {
		server = os.Getenv("REX_SERVER")
	}
	if !strings.HasPrefix(server, "unix://") {
		return fmt.Errorf("Rex picker requires a local Unix server")
	}
	binary, _ := cmd.Flags().GetString("rex-binary")
	if binary == "" {
		binary = os.Getenv("SESH_REX_BINARY")
	}
	if binary == "" {
		var err error
		binary, err = exec.LookPath("rex")
		if err != nil {
			return err
		}
	}
	if base == nil {
		base = NewBaseDeps()
	}
	backend := rex.NewBackend(base.Shell, binary, server, client)
	launch, _ := cmd.Flags().GetBool("launch")
	if launch {
		executable, err := os.Executable()
		if err != nil {
			return err
		}
		return backend.Launch(origin, executable)
	}
	if !strings.HasPrefix(os.Getenv("REX_BLOCK"), "block:") {
		return fmt.Errorf("run the Rex picker inside a Rex terminal, or use --launch")
	}
	identity, err := backend.ServerIdentity()
	if err != nil {
		return err
	}
	directory, err := agentstatus.DefaultDirectory()
	if err != nil {
		return err
	}
	close, err := agentstatus.StartPicker(directory, identity)
	if err != nil {
		return err
	}
	defer close()
	startup, _ := cmd.Flags().GetString("startup-lease")
	if startup != "" {
		if filepath.Dir(startup) != directory || !strings.HasPrefix(filepath.Base(startup), "picker-"+agentstatus.Filename(identity, "")+"-") {
			return fmt.Errorf("invalid Rex startup lease")
		}
		info, err := os.Lstat(startup)
		if err != nil || !info.Mode().IsRegular() || time.Since(info.ModTime()) > 5*time.Second {
			return fmt.Errorf("Rex startup lease expired")
		}
		ready, err := os.OpenFile(startup+".ready", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		if err := ready.Close(); err != nil {
			return err
		}
	}
	reader := agentstatus.NewReader(directory)
	find := newRexFinder(base.Shell, base.Exec.LookPath, os.Getenv("SHELL"))
	fetch := func(source picker.TreeSource) (picker.TreeData, error) {
		data := picker.TreeData{Statuses: map[string]agentstatus.Snapshot{}}
		if source == picker.TreeFind {
			home, err := os.UserHomeDir()
			if err != nil {
				return data, err
			}
			data.Entries, err = find(home)
			return data, err
		}
		if source != picker.TreeTmux && source != picker.TreeNeovim {
			return data, fmt.Errorf("unsupported Rex picker source")
		}
		snapshot := backend.Snapshot
		if source == picker.TreeNeovim {
			snapshot = backend.EditorSnapshot
		}
		topology, err := snapshot()
		if err != nil {
			return data, err
		}
		if topology.Server != identity {
			return data, fmt.Errorf("Rex server restarted; reopen the picker")
		}
		data.Topology = topology
		if source == picker.TreeNeovim {
			return data, nil
		}
		for _, session := range topology.Sessions {
			for _, window := range session.Windows {
				for _, pane := range window.Panes {
					if status, err := reader.Read(topology.Server, pane.ID, time.Now()); err == nil {
						data.Statuses[pane.ID] = status
					}
				}
			}
		}
		return data, nil
	}
	query, _ := cmd.Flags().GetString("query")
	open := func(selection picker.TreeSelection) error {
		navigation, err := rex.NewNavigation(backend, origin)
		if err != nil {
			return err
		}
		switch selection := selection.(type) {
		case picker.TreeLiveSelection:
			return navigation.FocusFromPicker(selection.Target, os.Getenv("REX_BLOCK"))
		case picker.TreeNameSelection:
			return navigation.ConnectDirectoryFromPicker(selection.Name, os.Getenv("REX_BLOCK"))
		default:
			return fmt.Errorf("unknown Rex selection")
		}
	}
	_, selected, err := picker.PickTreeWithOptions(fetch, query, picker.TreeOptions{Label: "Rex", LiveSourceLabel: "rex", FindOnly: true, Neovim: true, Open: open})
	return backend.FinishPicker(origin, selected, err)
}
