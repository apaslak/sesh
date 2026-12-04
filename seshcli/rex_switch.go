package seshcli

import (
	"fmt"
	"strings"

	"github.com/joshmedeski/sesh/v2/rex"
	"github.com/joshmedeski/sesh/v2/sessiontree"
	"github.com/spf13/cobra"
)

// NewRexSwitchCommand shares tracked navigation with the Rex picker, without tmux dependencies.
func NewRexSwitchCommand(base *BaseDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rex-switch",
		Short: "Switch Rex sessions with explicit previous-session history",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			session, _ := cmd.Flags().GetString("session")
			last, _ := cmd.Flags().GetBool("last")
			if (session != "") == last {
				return fmt.Errorf("pass exactly one of --session or --last")
			}
			if session != "" && (!strings.HasPrefix(session, "session:") || len(session) == len("session:")) {
				return fmt.Errorf("--session requires a full Rex session ID")
			}
			client, _ := cmd.Flags().GetString("client")
			origin, _ := cmd.Flags().GetString("origin")
			server, _ := cmd.Flags().GetString("rex-server")
			binary, _ := cmd.Flags().GetString("rex-binary")
			if !strings.HasPrefix(client, "client:") || !strings.HasPrefix(origin, "block:") ||
				!strings.HasPrefix(server, "unix://") || binary == "" {
				return fmt.Errorf("pass an originating --client, --origin, explicit --rex-binary and local --rex-server")
			}
			if base == nil {
				base = NewBaseDeps()
			}
			navigation, err := rex.NewNavigation(rex.NewBackend(base.Shell, binary, server, client), origin)
			if err != nil {
				return err
			}
			if last {
				return navigation.Previous()
			}
			return navigation.Focus(sessiontree.SessionTarget{Session: session})
		},
	}
	cmd.Flags().String("client", "", "originating Rex app client ID")
	cmd.Flags().String("origin", "", "originating real Rex pane ID")
	cmd.Flags().String("rex-binary", "", "absolute path to Rex executable")
	cmd.Flags().String("rex-server", "", "explicit local Rex Unix server endpoint")
	cmd.Flags().String("session", "", "destination Rex session ID")
	cmd.Flags().Bool("last", false, "return to the previous tracked session")
	return cmd
}
