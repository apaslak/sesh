# Set up sesh-fork

This fork adds an agent-focused tmux picker with OpenCode V2 status. Install it
beside upstream `sesh`, not over it. **No Go toolchain or repository clone needed.**

## Rex (opt-in, source build)

Rex support coexists with tmux: `picker --tree` remains the tmux picker;
`picker --rex` uses the same live agent list with a Rex backend.
This path targets a local Rex server over its Unix socket, with the current
OpenCode V2 CLI bridge (tested with plugin API 2.3.2).

Build a separately named binary, leaving an existing `sesh-fork` untouched:

```sh
go build -o "$HOME/.local/bin/sesh-rex" .
```

Enable **Remote Control** in Rex's Settings → General so the picker can select
sessions in the app that opened it. `fd` must be available in the normal terminal
shell's PATH for directory search.

Add the following to Rex's `init.lua`, substituting your absolute paths.
`command -v rex` identifies the installed CLI; prefer its `Versions/Current`
path rather than pinning a numbered app version. `rex whoami --json` reports the
server endpoint. Do not replace your other bindings:

```lua
dofile("/absolute/path/to/sesh/integrations/rex.lua")({
  sesh = "/absolute/path/to/.local/bin/sesh-rex",
  rex = "/absolute/path/to/Rex Server.app/Contents/MacOS/rex",
  server = "unix:///absolute/path/to/rex/server.sock",
})
```

Run `rex config check`, then `rex config reload` using that verified Rex binary.
This adds only **Ctrl+B, t**; cmd+k and tmux binaries/configuration are unchanged.

- The picker opens in a temporary floating terminal. Escape closes it.
- Agents appear before ordinary sessions, ranked unread → attention → working →
  read → idle/unavailable. Enter opens the selected exact pane or session.
- Ctrl+F finds directories; Enter creates a shell session there, or reuses a
  live session at the same canonical directory. Ctrl+T returns to the live list.
- Ctrl+V lists foreground Neovim instances inside Rex, searchable by Rex session
  name and Neovim working directory. Enter focuses the exact pane; Ctrl+T restores
  the main list's search and selection. Suspended editors and editors inside nested
  tmux are not discovered. No SwiftBar or Neovim plugin is needed; current files
  are not tracked.
- Live refresh retains query/selection. Config, zoxide and all-source controls
  are not offered in the initial Rex mode.
- Each fresh inventory uses one short-lived Rex CLI connection for all session
  and process reads, rather than launching a command per pane. No background
  service or cached session list is required.
- The same [OpenCode bridge](plugins/opencode-sesh/README.md) publishes
  conversation titles, directories and execution status. Without usable bridge
  metadata, command-recognized agents show unavailable, never guessed idle.
- The launcher uses a login shell without loading interactive shell plugins.
  Directory search resolves `fd` lazily, falling back to your interactive shell's
  PATH once if needed; command arguments remain argv rather than shell text.
- Private directory mappings remember sessions even after the shell changes cwd.
  External-session matching uses the owning shell's cwd, not a foreground command
  temporarily running elsewhere. Ambiguous/incomplete observations fail rather
  than select arbitrarily or create a duplicate.
- Session startup checks the selected directory inside the new terminal before
  executing the login shell, so a removed directory cannot silently open home.
- Navigation/creation failures stay visible in the picker. Enter dismisses the
  error back to the list; Escape cancels. The picker closes only after success
  or cancellation, not while an operation is still running.
- If session creation loses its response, a pending record prevents a blind retry
  from creating duplicates. Inspect the live list and the registry path printed
  in the error before removing only that directory's pending entry.
- A concurrent/stale directory or launch lock fails closed; do not remove one
  until the corresponding launcher has stopped.

### Previous-session hotkeys

The picker shares explicit per-app session history with `sesh-rex rex-switch`.
This avoids Rex's pane-focus history losing the session when a temporary picker
pane closes. History records the real originating tab/pane only after a successful
cross-session switch. Same-session selections and cancelling the picker leave the
previous session unchanged.

Custom hotkeys can call the same command using the originating action context:

```lua
local argv = {
  "/absolute/path/to/.local/bin/sesh-rex", "rex-switch",
  "--client", ctx.client_id, "--origin", ctx.block_id,
  "--rex-binary", "/absolute/path/to/rex",
  "--rex-server", "unix:///absolute/path/to/rex/server.sock",
  "--last",
}
local result, err = rex.exec(argv, { timeout = 10 })
if not result then error(err) end
if not result.ok then error(result.stderr) end
```

For a Notes shortcut, look up the unique session labeled `notes`, then replace
`"--last"` with `"--session", notes_session_id`. Do not use the temporary picker
block as `--origin`. Shift+L can then toggle between the last two tracked sessions,
restoring the exact originating tab/pane.

History starts empty and is isolated by Rex server instance and originating app.
Native cmd+k switches are not tracked: if the current session differs from the
last tracked destination, previous-session navigation fails rather than guessing.
Select a session through the picker or Notes shortcut to restart tracking.
Deleted targets and corrupt state produce errors; there is no arbitrary-session
fallback. Uncertain navigation or a failed history commit disables previous-session
navigation until a successful explicit switch. A stale navigation lock fails closed;
inspect the reported lock and ensure its process has stopped before removing it.
Private JSON records and locks live under `$XDG_STATE_HOME/sesh/rex`
(default `~/.local/state/sesh/rex`).

Deploy the updated binary and hotkey configuration together. Replacing an installed
`sesh-rex` and reloading live Rex configuration are separate, explicit setup actions;
editing/building this source does neither.

Test before relying on it: open/Enter to an agent, Ctrl+F create/reuse a session,
Escape, status refresh, and completion remaining unread while covered/blurred.
If the bridge already references this source checkout, OpenCode may reload it
when source changes; no second plugin installation is needed.

Controlled Lua collector tests run in `go test ./rex` without Rex installed.
For a read-only compatibility check against an explicit local Rex server
(no navigation, session creation, or configuration reload):

```sh
SESH_REX_TEST_SERVER="unix:///absolute/path/to/rex/server.sock" go test ./rex -run TestInventoryLive -v
```

For a disposable-server navigation regression check (requires the Rex CLI; no app
navigation or existing sessions are touched):

```sh
SESH_REX_ISOLATED_TEST=1 go test -race ./rex -run '^TestNavigationIsolated$' -v
```

Release packaging is prepared here; downloadable fork assets become available
only after a maintainer publishes a release. Do not use upstream release assets
or `brew install sesh` for this feature.

## 1. Requirements

- macOS or Linux, ARM64 or x86-64.
- tmux with `display-popup` support (3.2+).
- OpenCode V2, with compatible public CLI plugin APIs (tested on 2.0.26).
- [Bun](https://bun.sh/docs/installation) for plugin dependency installation.
  Release users do not need to compile Go or TypeScript.
- Optional: zoxide for directory history; `fd` for the picker's directory search.

The picker targets local tmux panes. Remote tmux servers and headless agents are
not discovered. A local OpenCode CLI may connect to a remote OpenCode service.

## 2. Download and verify

Open [this fork's Releases](https://github.com/apaslak/sesh/releases). Download
`checksums.txt` and one **sesh-fork** archive from the same release. Do not use
GitHub's automatic source-code archives.

Run `uname -s` and `uname -m` to choose:

| System | Architecture | Archive suffix |
| --- | --- | --- |
| macOS (`Darwin`) | Apple Silicon (`arm64`) | `_darwin_arm64.tar.gz` |
| macOS (`Darwin`) | Intel (`x86_64`) | `_darwin_amd64.tar.gz` |
| Linux | ARM64 (`aarch64` or `arm64`) | `_linux_arm64.tar.gz` |
| Linux | x86-64 (`x86_64`) | `_linux_amd64.tar.gz` |

In the download directory, set `archive` to the filename you downloaded:

```sh
archive="sesh-fork_<version>_darwin_arm64.tar.gz"
```

Replace `<version>` and the OS/architecture suffix with your release's filename.
On macOS:

```sh
grep -F "  $archive" checksums.txt | shasum -a 256 -c -
```

On Linux:

```sh
grep -F "  $archive" checksums.txt | sha256sum -c -
```

Continue only when the command succeeds and reports your archive **OK**. Checksums
detect corrupted downloads, not a compromised release publisher.

## 3. Keep the bundle in a stable location

Each archive contains `sesh-fork`, this guide, a license, and
`plugins/opencode-sesh/` from the same revision. Extract it into a versioned
directory under your home. Keep the plugin there, not in a temporary download
folder.

```sh
mkdir -p "$HOME/.local/share/sesh-fork"
tar -xzf "$archive" -C "$HOME/.local/share/sesh-fork"
bundle="$HOME/.local/share/sesh-fork/${archive%.tar.gz}"
"$bundle/sesh-fork" --version
"$bundle/sesh-fork" picker --help
```

The binary can stay here; no copying into `~/.local/bin/sesh` is necessary.
`picker --help` should list `--tree`. On macOS, downloaded executables may need
approval through System Settings → Privacy & Security. These builds are not
Developer ID signed/notarized; do not globally disable Gatekeeper.

## 4. Enable the OpenCode CLI plugin

Install the bundled plugin's pinned dependencies:

```sh
cd "$bundle/plugins/opencode-sesh"
bun install --frozen-lockfile
pwd
```

Add the printed **absolute path** to the existing `plugins` array in
`~/.config/opencode/cli.json` (or `$XDG_CONFIG_HOME/opencode/cli.json`). Preserve
all other plugins and settings. Example entry, not a replacement config:

```json
{
  "plugins": [
    "/absolute/path/to/sesh-fork_<version>_darwin_arm64/plugins/opencode-sesh"
  ]
}
```

Do not put it in `opencode.json` as a server-only plugin. The local CLI owns the
tmux pane identity. **Restart each OpenCode terminal client inside tmux**, then
open a conversation. The same installed plugin supports tabs disabled.

## 5. Add a tmux shortcut

Print your absolute binary path:

```sh
printf '%s\n' "$bundle/sesh-fork"
```

Add these lines to your tmux config, replacing the example binary path with that
output. Choose a key that does not overwrite a shortcut you want to keep:

```tmux
set -g focus-events on
bind-key t display-popup -w 64% -h 70% -E "/absolute/path/to/bundle/sesh-fork picker --tree"
```

Reload the config you edited, e.g.:

```sh
tmux source-file ~/.config/tmux/tmux.conf
```

If your config lives at `~/.tmux.conf`, source that file instead. Use an absolute
binary path in bindings; tmux does not inherit shell aliases. Upstream `sesh`
remains untouched, although both binaries use the usual sesh config/cache paths.

## 6. Use and check it

Press your tmux prefix, then `t` (or your chosen key). One searchable list shows:

- OpenCode agents first: status symbol/word, `session > conversation`, and a
  right-aligned conversation directory underneath.
- Agent-free tmux sessions below: names only. No duplicate session rows for
  agent-containing sessions.

Tab/Shift-Tab or arrows select rows; Enter focuses the exact agent pane or the
session's active pane. Search matches titles, session names, status, and paths.
Ctrl-A/T/G/X/F selects all/tmux/config/zoxide/find. No previews or deletion.

Status: `○ idle`, `● working`, `! attention`, `◆ unread`, `✓ read`, or
`? unavailable`. Highlighting a row does **not** acknowledge completion.

### If an agent says unavailable

1. Confirm the tmux binding runs this bundle's `sesh-fork`, not upstream `sesh`.
2. Confirm the plugin's absolute path and successful `bun install`.
3. Restart the OpenCode **terminal client**, inside tmux, and open a conversation.
4. Look for fresh records under `$XDG_STATE_HOME/sesh/opencode`, or
   `~/.local/state/sesh/opencode` when that variable is unset. The client and picker
   must use the same state directory. Missing/invalid records or heartbeats older
   than five seconds are unavailable, never assumed idle.
5. Check OpenCode CLI plugin errors if records never appear. A missing path field
   displays `path unavailable`; the pane working directory is not substituted.

Permission/form requests and execution failures need attention. Completion
read/unread depends on actual pane visibility. Any open sesh picker temporarily
suppresses read acknowledgement server-wide; unrelated popups are not tracked.
Real completion/request/restart flows are not yet fully integration-verified.
See the bundled [plugin README](plugins/opencode-sesh/README.md) for details.

## Updates and removal

Download and verify a new release, extract beside the old bundle, install its
plugin dependencies, and update both absolute paths. Restart OpenCode clients and
reload tmux. Keep the old bundle until the new one works; do not mix a new binary
with an old plugin unintentionally.

To remove: remove only this plugin entry and your fork binding, restart clients,
and delete the bundle you installed. Do not remove shared sesh config/cache or
other plugin settings. Nothing in these steps installs or replaces upstream sesh.

## Maintainers: package without publishing

Requires Go 1.26+, GoReleaser v2, and Bun for plugin checks. From the repo root:

```sh
goreleaser check
goreleaser release --snapshot --skip=publish
```

Use a fresh output directory (default `dist/`); do not erase existing artifacts
you need. Inspect all four archives and `checksums.txt`, execute the native binary,
and test the extracted plugin rather than only the source checkout.

The release workflow runs on `v*` tags and creates a **draft release** in
`apaslak/sesh` using its repository `GITHUB_TOKEN`. It tests the Go code and plugin
before uploading. Homebrew/AUR publishing is disabled. Publishing requires a
separate deliberate tag/push and manual review/publication of the draft; local
snapshot commands above do not push tags or publish releases.
