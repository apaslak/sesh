package seshcli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/joshmedeski/sesh/v2/lister"
	"github.com/joshmedeski/sesh/v2/model"
	"github.com/joshmedeski/sesh/v2/picker"
)

func NewPickerCommand(base *BaseDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "picker",
		Aliases: []string{"pick", "pk"},
		Short:   "Interactive session picker",
		RunE: func(cmd *cobra.Command, args []string) error {
			if useRex, _ := cmd.Flags().GetBool("rex"); useRex {
				if tree, _ := cmd.Flags().GetBool("tree"); tree {
					return fmt.Errorf("cannot combine --rex and --tree")
				}
				return runRexPicker(cmd, base)
			}
			deps, err := buildDeps(cmd, base)
			if err != nil {
				return err
			}
			if deps.CachingLister != nil {
				defer deps.CachingLister.Wait()
			}
			if tree, _ := cmd.Flags().GetBool("tree"); tree {
				return runTreePicker(cmd, deps)
			}

			config, _ := cmd.Flags().GetBool("config")
			tmux, _ := cmd.Flags().GetBool("tmux")
			zoxide, _ := cmd.Flags().GetBool("zoxide")
			hideAttached, _ := cmd.Flags().GetBool("hide-attached")
			tmuxinator, _ := cmd.Flags().GetBool("tmuxinator")
			hideDuplicates, _ := cmd.Flags().GetBool("hide-duplicates")

			listerOpts := lister.ListOptions{
				Config:         config,
				HideAttached:   hideAttached,
				Tmux:           tmux,
				Zoxide:         zoxide,
				Tmuxinator:     tmuxinator,
				HideDuplicates: hideDuplicates,
			}
			fetchFunc := func() (model.SeshSessions, error) {
				return deps.Lister.List(listerOpts)
			}

			var pickerOpts picker.PickerOptions
			if cmd.Flags().Changed("icons") {
				showIcons := true
				pickerOpts.ShowIcons = &showIcons
			} else {
				showIcons := deps.Config.TUI.ShowIcons
				pickerOpts.ShowIcons = &showIcons
			}
			if cmd.Flags().Changed("separator-aware") {
				separatorAware := true
				pickerOpts.SeparatorAware = &separatorAware
			}
			if cmd.Flags().Changed("prompt") {
				prompt, _ := cmd.Flags().GetString("prompt")
				pickerOpts.Prompt = &prompt
			} else if deps.Config.TUI.Prompt != "" {
				pickerOpts.Prompt = &deps.Config.TUI.Prompt
			}
			if cmd.Flags().Changed("no-alias-auto") {
				disableAliasAutoConnect, _ := cmd.Flags().GetBool("no-alias-auto")
				pickerOpts.DisableAliasAutoConnect = &disableAliasAutoConnect
			}
			// --no-preview wins over --preview so it can override a --preview
			// baked into an alias or wrapper script.
			if cmd.Flags().Changed("preview") {
				preview, _ := cmd.Flags().GetBool("preview")
				pickerOpts.Preview = &preview
			}
			if cmd.Flags().Changed("no-preview") {
				preview := false
				pickerOpts.Preview = &preview
			}
			if cmd.Flags().Changed("placeholder") {
				placeholder, _ := cmd.Flags().GetString("placeholder")
				pickerOpts.Placeholder = &placeholder
			} else if deps.Config.TUI.Placeholder != "" {
				pickerOpts.Placeholder = &deps.Config.TUI.Placeholder
			}
			if cmd.Flags().Changed("query") {
				query, _ := cmd.Flags().GetString("query")
				pickerOpts.Query = &query
			}

			chosen, err := deps.Picker.Pick(fetchFunc, pickerOpts)
			if err != nil {
				return err
			}

			if chosen == "" {
				return nil
			}

			if _, err := deps.Connector.Connect(chosen, model.ConnectOpts{}); err != nil {
				return err
			}

			return nil
		},
	}

	cmd.Flags().BoolP("config", "c", false, "show configured sessions")
	cmd.Flags().BoolP("tmux", "t", false, "show tmux sessions")
	cmd.Flags().BoolP("zoxide", "z", false, "show zoxide results")
	cmd.Flags().BoolP("hide-attached", "H", false, "don't show currently attached sessions")
	cmd.Flags().BoolP("icons", "i", false, "show icons")
	cmd.Flags().BoolP("tmuxinator", "T", false, "show tmuxinator configs")
	cmd.Flags().BoolP("hide-duplicates", "d", false, "hide duplicate entries")
	cmd.Flags().BoolP("separator-aware", "s", false, "match spaces to separators (-_/\\)")
	cmd.Flags().StringP("prompt", "p", "", "prompt shown in the picker TUI")
	cmd.Flags().String("placeholder", "", "placeholder text in the picker TUI")
	cmd.Flags().StringP("query", "q", "", "prefill the picker's filter with this query")
	cmd.Flags().Bool("no-alias-auto", false, "don't auto-connect when an alias is fully typed")
	cmd.Flags().Bool("preview", false, "show a preview of the highlighted session beside the list")
	cmd.Flags().Bool("no-preview", false, "hide the preview pane")
	cmd.Flags().Bool("tree", false, "live tmux session/window/pane tree with OpenCode status")
	cmd.Flags().Bool("rex", false, "live Rex sessions and OpenCode conversations")
	cmd.Flags().String("client", "", "originating Rex app ID")
	cmd.Flags().String("origin", "", "originating Rex pane ID")
	cmd.Flags().String("rex-binary", "", "absolute path to the Rex CLI")
	cmd.Flags().String("rex-server", "", "local Rex server endpoint")
	cmd.Flags().Bool("launch", false, "open the Rex picker in a floating terminal")
	cmd.Flags().String("startup-lease", "", "internal launcher readiness lease")
	_ = cmd.Flags().MarkHidden("startup-lease")

	return cmd
}
