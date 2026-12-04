# Repository guidance

Sesh is a Go 1.26+ CLI for tmux session management. This personal fork adds an
agent-first session picker for both tmux and Rex, with OpenCode V2 CLI status.
The goal is one searchable list answering: which agents need me, which are
working, and where can I resume work?

## Fork scope and behavior

- Keep upstream/ordinary picker behavior intact. `picker --tree` opts into tmux;
  `picker --rex` opts into Rex. Both share the Bubble Tea picker and status model.
- Show each displayed agent conversation with status and exact-pane navigation.
  Show ordinary session rows only when they contain no displayed agents.
- Rank agents unread → attention → working → read → idle/unavailable, then
  ordinary sessions. Highlighting is not read acknowledgement; actual visibility
  and execution-aware completion determine read/unread.
- Rex support currently targets a local Unix-socket server. Its launcher opens a
  temporary floating terminal via Ctrl+B, t; preserve Rex's native cmd+k picker.
  Ctrl+F searches directories; Enter creates or reuses a session at the canonical
  directory. Ctrl+T returns to the live list; Escape cancels.
- OpenCode's local CLI plugin owns terminal identity, displayed conversation,
  descendant execution/report tracking, and read acknowledgement. The picker
  consumes metadata; do not replace this with Rex's native status acknowledgement.

Start with [FORK_SETUP.md](FORK_SETUP.md) for installation/bindings and
[the plugin README](plugins/opencode-sesh/README.md) for status semantics and
limitations. Rex source support and setup are documented there; do not assume
published release assets include it.

## Code map

- `main.go` → `seshcli/`: Cobra commands; `seshcli/deps.go` wires dependencies.
- `lister/`, `connector/`, `namer/`: source listing, connections, session naming.
- `model/`, `configurator/`: shared types and TOML configuration.
- `tmux/`, `zoxide/`, `tmuxinator/`: external tool integrations.
- `picker/`: Bubble Tea UI. `tree.go` and `tree_filter.go` power both opt-in
  backends; keep ordinary picker behavior unchanged without `--tree`/`--rex`.
- `tmux/tree.go`: server-wide topology and stable session/window/pane targets.
- `sessiontree/`: terminal-neutral snapshots and typed navigation targets shared
  by tmux and Rex; retain session/window ancestry.
- `rex/`: explicit server/client integration, topology, exact navigation,
  floating launcher, canonical directory registry and guarded shell startup.
- `seshcli/picker_rex.go`, `seshcli/rex_finder.go`: Rex orchestration and lazy
  `fd` resolution, including interactive-PATH fallback.
- `integrations/rex.lua`: distributable Rex action/binding installer.
- `agentstatus/`: validated local status snapshots and picker visibility leases.
- `plugins/opencode-sesh/`: independent TypeScript/Bun OpenCode V2 CLI plugin.
  Root `tui.ts` is required for local-directory plugin discovery; `src/terminal.ts`
  selects the tmux/Rex adapter while retaining shared observation/status logic.

See `CONTRIBUTING.md` for broader development and benchmark guidance.

## Development checks

Generate ignored `mock_*.go` files before testing a fresh checkout or after
changing interfaces. Do not hand-edit or commit generated mocks. If stale mocks
prevent generation, discover them with a glob and remove only the affected
generated files; do not delete unrelated work.

```sh
GOFLAGS="-buildvcs=false" go tool mockery
go test -race ./...
go vet ./...
go build ./...
```

Use focused package tests while iterating, then the full checks before claiming
completion. Run `gofmt` on changed Go files. Benchmark listing/filtering changes
using the commands in `CONTRIBUTING.md`; do not benchmark under `-race`.

For plugin changes, run these from `plugins/opencode-sesh/`:

```sh
bun install --frozen-lockfile
bun test
bun run typecheck
```

## Change constraints

- Make small changes following existing interfaces, wrappers, error handling,
  and `slog` patterns. Test behavior, not implementation details.
- Keep TOML fields/defaults and `sesh.schema.json` synchronized. Check schema
  coverage whenever changing configuration structs in `model/` or parsing in
  `configurator/`.
- Preserve TypeScript type safety: no `any`, type assertions, or non-null
  assertions. Validate boundary inputs; use discriminated unions for states.
- OpenCode integration targets V2 public APIs. Do not substitute V1 APIs or
  infer pane identity from the shared server; the local CLI owns that context.
- Missing, malformed, disconnected, or stale agent data is unavailable—not
  idle or successful. Highlighting a picker row must not acknowledge completion.
- Use stable tmux IDs and retain session ancestry for linked windows. Sanitize
  externally supplied labels before rendering them.
- Rex operations must explicitly target the originating server/app. Scope block
  inspection to its session (`block inspect -s <block ID> <block ID> --json`);
  implicit CLI session context can point elsewhere.
- Navigation/creation errors must stay visible until dismissed. If cross-session
  selection succeeds but exact-pane focus fails, return to the error-bearing
  picker. Do not close it on failure or while an operation is pending.
- Directory reuse must use canonical paths and the owning shell's cwd, not a
  foreground command's cwd. Incomplete/ambiguous observations and uncertain
  creation fail closed; never blindly retry into a duplicate session. Validate
  the directory inside the new terminal before starting its login shell so Rex
  cannot silently fall back to home.
- Keep startup responsive without sacrificing fresh observations, visibility
  leases, or directory validation. See `FORK_SETUP.md` for current setup details.

## Safe builds and integration tests

Avoid `go install` and `just build` unless replacing the installed `sesh` is
explicitly requested. Build this fork under a separate name instead:

```sh
mkdir -p "$HOME/.local/bin"
go build -o "$HOME/.local/bin/sesh-fork" .
```

Use an absolute binary path in tmux bindings; do not rely on shell aliases.
Separate binaries still share default sesh configuration/cache locations.
For Rex, build as `sesh-rex` instead, leaving installed `sesh-fork` untouched.
Replacing either installed binary still requires authorization.

Use disposable tmux servers (`tmux -L <unique-name> -f /dev/null ...`) for live
tests. Clean up only the server created by the test, never existing user panes
or sessions. Do not edit personal tmux/OpenCode configs, install the plugin,
replace binaries, or reload live configuration without explicit authorization.
For Rex live checks, create disposable sessions, retain their returned IDs, and
remove only those sessions. Restore the app's prior session afterward. Preserve
existing session names and user bindings; do not toggle Remote Control yourself.
Plugin setup and known limitations: `plugins/opencode-sesh/README.md`.

---

_Last updated: 2026-12-04_
