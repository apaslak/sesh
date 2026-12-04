# OpenCode V2 → sesh status bridge (tmux and Rex)

For a prebuilt fork binary plus this plugin, start with
[the fork setup guide](../../FORK_SETUP.md). Source-checkout development/setup is
described below.

CLI-only plugin for `sesh picker --tree` (tmux) or `sesh picker --rex` (local Rex).
Targets OpenCode **2.3.2** with compatible public CLI APIs.
For tmux, enable focus events:

```tmux
set -g focus-events on
```

From this directory:

```sh
bun install --frozen-lockfile
bun test
bun run typecheck
```

Add this directory's absolute path to `plugins` in
`~/.config/opencode/cli.json`, preserving other entries/settings:

```json
{
  "plugins": ["/absolute/path/to/sesh/plugins/opencode-sesh"]
}
```

OpenCode reloads CLI configuration automatically; use `/reload` if a client needs
a forced reload. Do not install this as a server-only
plugin: OpenCode's shared service does not own a tmux pane.

The plugin observes the displayed conversation (no tab rows), execution outcome,
and pending permissions/forms in its conversation family. Metadata includes the
conversation's `location.directory`, not the pane's working directory. Reload
existing clients after updating the plugin to publish that optional field;
older snapshots remain readable but display `path unavailable`. It writes private,
atomic, versioned metadata under `$XDG_STATE_HOME/sesh/opencode` (default
`~/.local/state/sesh/opencode`), refreshed every second. No prompts, messages,
permission contents or errors are copied into records. Owner-specific files
prevent a reloading instance from deleting its replacement's status.

- Idle: no execution/completion; interrupted work returns here.
- Working: execution underway, including retries, child/grandchild execution
  chains, pending subagent reports and the parent's follow-up response. Only the
  displayed session's subtree counts; ancestors and siblings do not block.
- Needs attention: permission, form/question, or failed execution. Focus does
  not dismiss failure; the next execution does.
- Finished · unread/read: successful outcome and whether it was viewed.

Read means the displayed conversation's pane is visible to a focused attached
tmux client. External navigation counts too. The sesh tree picker holds a
short-lived lease preventing popup-covered completions from being marked read.
Other tmux popups are not tracked by that lease; terminal focus events may cover
them, but do not rely on that. Multiple clients are conservative: an open sesh
picker on this server temporarily prevents acknowledgement in all clients.

Disconnected, stale (>5 seconds), invalid, or absent records are unavailable,
never guessed idle. Observations have a three-second deadline; cleanup cancels
pending requests, and late responses cannot publish or acknowledge completion.
Unknown focus does not count as viewed. A successful
completion is recovered from V2's explicit outcome and idle revision after
reconnect; acknowledgement is persisted in CLI plugin storage.

Independent background shell/image/Code Mode jobs are not part of this completion
barrier. Their owning session still counts when actively executing. Child/report
inventories are read before coordinator activity so report handoff cannot appear
as a completed chain. Unknown ancestry or request failures leave the record
unavailable rather than guessing success. Attention still uses the existing
conversation-family permission/form view.

State is staged while persistence waits. Acknowledgement checks current
activity/route/focus inside the storage updater after acquiring its lock. Changes
before that point cannot mark a result read; later changes discard stale local
state/publication without undoing an acknowledgement that was valid when committed.

This targets local OpenCode terminals inside local tmux. A remote OpenCode
service is accessed through the terminal's configured client; remote tmux and
headless OpenCode instances are not discovered.

## Rex terminals

The same plugin recognizes a process-local `REX_BLOCK` and local `REX_SERVER`.
`SESH_REX_BINARY` can name an explicit Rex executable; otherwise it resolves `rex`
from the terminal's PATH. Nested tmux keeps its existing tmux identity.
Outside either supported terminal context, the plugin is inert.

Rex records use a disjoint `rex:<server instance ID>` namespace with full block
IDs. Read/unread remains this plugin's execution-aware state, not Rex's native
status acknowledgment. Read requires an affirmative terminal focus event, the
active window/focused pane, and no live sesh picker lease. Initial/unknown focus
does not acknowledge work. API failure, disconnection or a server restart cannot
mark a result read; unusable metadata expires rather than claiming idle.

The existing descendant-chain completion barrier, pending report checks,
permission/forms, owner-specific records and persistent acknowledgment are
shared unchanged. No native OSC status reporting is installed by this port.
See [Rex setup](../../FORK_SETUP.md#rex-opt-in-source-build) for the launcher.

Development dependencies are local to this package; Go builds need none of them.
