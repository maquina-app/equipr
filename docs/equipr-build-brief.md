# Building `equipr` — a hand-off package for a coding agent

This is everything needed to hand `equipr`'s implementation to a coding agent (Claude Code, Codex, whichever) and have it work from a clear brief instead of improvising. It has four pieces:

1. **This document** — how to assemble the hand-off, the tech stack decisions, and the actual prompt to paste.
2. **`.goreleaser.yaml`** — cross-platform release config, ready to drop into the repo root.
3. **`ci.yml`** — build/vet/test on every push, goes to `.github/workflows/ci.yml`.
4. **`release.yml`** — runs goreleaser on tag push, goes to `.github/workflows/release.yml`.

## Before you start a session

1. Create a new empty repo, initialize `git`, `go mod init` with your module path.
2. Save the three prior spec documents into `docs/` in that repo, with these exact filenames (the prompt below refers to them by name):
   - `docs/agent-locations.md` — *Where Claude Code, Codex, OpenCode, and Pi look for skills & global instructions*
   - `docs/ap-vs-marketplace.md` — *Mapping Anthropic's Plugin/Marketplace Spec onto Agent Plugins v1.0.0*
   - `docs/equipr-spec.md` — the `equipr` spec itself
3. Drop `.goreleaser.yaml`, `ci.yml` → `.github/workflows/ci.yml`, and `release.yml` → `.github/workflows/release.yml` into place.
4. Commit that scaffold as-is before opening the agent session — gives the agent (and you) a clean starting diff to review against.
5. Open a fresh session in that repo and paste the prompt in §2 as your first message.

---

## 1. Tech stack decisions

Worth reading before you hand this off — everything here is also embedded in the prompt, but you may want to swap something before you paste it.

| Concern | Choice | Why |
|---|---|---|
| CLI framework | [`spf13/cobra`](https://github.com/spf13/cobra) | The de facto standard for subcommand-shaped Go CLIs (`equipr add`, `equipr list`, ...); huge ecosystem, good help-text generation for free |
| Interactive prompts | [`charmbracelet/huh`](https://github.com/charmbracelet/huh) | The two places the spec calls for interaction — agent multi-select, conflict-resolution confirm — are exactly `huh`'s sweet spot: nice-looking inline forms without building a full Bubble Tea screen. (No TUI, per the spec's explicit non-goal — `huh` doesn't take over the terminal, it just renders one prompt at a time.) |
| XDG paths | [`adrg/xdg`](https://github.com/adrg/xdg) | Handles the `XDG_DATA_HOME`/`XDG_CACHE_HOME`/`XDG_CONFIG_HOME`/`XDG_STATE_HOME` fallback logic correctly across platforms instead of hand-rolling it |
| JSON surgical edits | [`tidwall/sjson`](https://github.com/tidwall/sjson) (write) + [`tidwall/gjson`](https://github.com/tidwall/gjson) (read) | The spec's hard requirement (principle 5: never touch a key you don't own) rules out unmarshal-modify-marshal for JSON targets — that reorders keys and can reformat things a human hand-edited. `sjson.Set` mutates one path in the raw text and leaves everything else byte-for-byte alone. Used for `~/.claude.json`, `~/.config/opencode/opencode.json`, `~/.config/mcp/mcp.json` |
| TOML surgical edits | **Hand-rolled**, not a library — see note below | Codex's `~/.codex/config.toml` is the one target with no equivalent of `sjson` in the Go ecosystem. `BurntSushi/toml` and `pelletier/go-toml` both round-trip through a full parse/marshal, which drops comments and can reorder tables — unacceptable under principle 5. The pragmatic fix: locate the `[mcp_servers.<name>]` header line by string match, replace only the lines belonging to that table (up to the next `[` header or EOF), and write everything outside those bounds back untouched. Use `pelletier/go-toml/v2` only for *reading* (parsing existing servers for `list`/diffing), never for writing |
| Git operations | Shell out to the system `git` binary via `os/exec`, not a Go git library | Matches the same reasoning as Claude Code's own marketplace tooling (documented in `docs/ap-vs-marketplace.md`): shelling out inherits the user's existing credential helpers, SSH agent, and `.gitconfig` URL rewrites for free. A pure-Go git library (`go-git`) would mean reimplementing all of that auth surface |
| npm sourcing | Shell out to `npm pack` | Same reasoning — inherits the user's existing npm auth/registry config instead of reimplementing the npm registry API |
| Archive sourcing | Standard library `net/http` + `archive/zip` | No dependency needed, this is a solved problem |
| Semver comparisons | [`Masterminds/semver/v3`](https://github.com/Masterminds/semver) | For comparing `Plugin.version` values where they're valid semver; the version-resolution cascade in the spec means not every version string will be, so treat comparison failures as "versions differ, can't rank them" rather than an error |
| File locking | [`gofrs/flock`](https://github.com/gofrs/flock) | For `$XDG_STATE_HOME/equipr/equipr.lock`, guarding concurrent writes to `installs.json` and target-agent config files |
| Testing | Standard library `testing` + [`stretchr/testify`](https://github.com/stretchr/testify) for assertions | Nothing exotic needed; the important test investment is golden-file tests for the JSON/TOML surgical editors specifically, since that's where a bug would silently corrupt someone's real config |
| Go version | `go 1.23` in `go.mod` for broad compatibility; build with whatever's current in CI (`setup-go` with `go-version: stable`) | No language feature here needs anything newer; no reason to force a floor higher than necessary |

---

## 2. The prompt

Everything below the line is meant to be pasted as-is into the agent session.

---

You're implementing `equipr`, a Go CLI. Before writing any code, read these three documents in full — they're the actual specification, not background reading:

1. `docs/agent-locations.md` — where each target coding agent (Claude Code, Codex CLI, OpenCode, Pi) keeps its skills directory and MCP server config, and in what format
2. `docs/ap-vs-marketplace.md` — how Anthropic's plugin marketplace format and the Agent Plugins v1.0.0 spec relate and differ
3. `docs/equipr-spec.md` — the full functional spec for this tool: commands, data model, install/update mechanics, conflict handling

Everything in this prompt is *additional* to those three documents, not a replacement for them. Where this prompt and `docs/equipr-spec.md` conflict, the spec wins — flag the conflict to me rather than silently picking one.

### Hard constraints (do not compromise on these)

- **Never register as a native plugin inside any target agent.** Only ever write to each agent's personal/global config surfaces (personal skills folder, global MCP config) — the same places a human would hand-edit. This is `equipr-spec.md` §1, principle 3, and it's the thing that makes the whole tool's cross-agent behavior consistent. Don't take a shortcut through Claude Code's own `/plugin` system, npm-global semantics, or anything agent-native.
- **Never touch a config key you don't own.** Every write into a shared agent config file (`~/.claude.json`, `~/.codex/config.toml`, `~/.config/opencode/opencode.json`, `~/.config/mcp/mcp.json`) is a targeted single-key merge. Every other key in that file must be byte-for-byte unchanged afterward. This is the reason the tech stack below specifies `sjson`/`gjson` for JSON and a hand-rolled table editor for TOML instead of unmarshal-modify-marshal round-trips — don't substitute a "simpler" approach that violates this.
- **No TUI.** Flag-driven CLI with small inline prompts only (agent multi-select at install time, conflict-resolution confirm). Don't reach for a full-screen Bubble Tea interface even if it'd look nicer — this was explicitly decided against.
- **Follow the XDG Base Directory layout exactly as specified** in `equipr-spec.md` §4 — don't invent your own directory scheme even if you'd lay it out differently.
- **Copy vs. symlink policy is not a free choice per-install** — it's fixed by target agent per `equipr-spec.md` §10.2 (copy for `claude-code`/`codex`, symlink for `opencode`/`pi`, individual-component symlinks only, never a whole-directory symlink). Implement it as specified, with `--mechanism` as an explicit override flag, not as the default logic.

### Tech stack

Use exactly these, don't substitute without asking:

- CLI: `spf13/cobra`
- Interactive prompts: `charmbracelet/huh`
- XDG paths: `adrg/xdg`
- JSON surgical edits: `tidwall/sjson` (write) + `tidwall/gjson` (read)
- TOML: hand-rolled surgical text editor for writes (locate `[mcp_servers.<name>]` by header line, replace only that table's lines); `pelletier/go-toml/v2` for read-only parsing (listing/diffing existing servers)
- Git: shell out to system `git` via `os/exec` — inherit the user's credential helpers/SSH agent, don't use a Go git library
- npm sourcing: shell out to `npm pack`
- Archives: standard library `net/http` + `archive/zip`
- Semver: `Masterminds/semver/v3`
- File locking: `gofrs/flock`
- Testing: standard library `testing` + `stretchr/testify`

### Repo layout

```
equipr/
├── cmd/equipr/main.go
├── internal/
│   ├── model/       # Source, Plugin, Component, InstallRecord types (equipr-spec.md §5)
│   ├── source/       # add/update, marketplace vs AP type detection & parsing (§6)
│   ├── fetchr/        # git clone/pull, npm pack, archive download (§8) — name avoids stdlib collision with "fetch"
│   ├── version/       # the version resolution cascade (§7)
│   ├── agent/          # per-agent detection + install path/format logic, one file per agent
│   │   ├── claudecode.go
│   │   ├── codex.go
│   │   ├── opencode.go
│   │   └── pi.go
│   ├── mcpmerge/       # the surgical JSON/TOML single-key editors — the highest-risk package, prioritize tests here
│   ├── install/         # install/uninstall/update orchestration, conflict handling (§10, §11)
│   ├── state/           # installs.json read/write, flock-based locking
│   ├── config/           # XDG path resolution, sources.json, config.toml
│   └── ui/                # huh-based prompts (agent multi-select, conflict confirm)
├── docs/                    # already populated per "before you start"
├── .goreleaser.yaml           # already populated
├── .github/workflows/
│   ├── ci.yml                  # already populated
│   └── release.yml              # already populated
├── go.mod
└── README.md
```

### Implementation phases

Work through these in order. Each phase has a definition of done — treat it as a checkpoint, not a suggestion. Write tests alongside each phase, not at the end. Stop and ask me before starting a phase if something in the three docs is ambiguous for that phase's scope — don't guess silently on anything touching the hard constraints above.

**Phase 0 — Scaffold**
Repo builds and runs `equipr --help` via cobra with all subcommands stubbed (no-op, printing "not implemented"). `go vet ./...` and `go test ./...` pass (trivially, nothing to test yet).
*Done when:* `go build ./...` succeeds, `equipr --help` lists every command from `equipr-spec.md` §6, §9, §10, §11, §13.

**Phase 1 — Data model + source add/list (no install yet)**
Implement `internal/model`, `internal/source` (type detection per §6.1, both origin forms in §6.2), `internal/fetchr` for git-based sources only (npm/archive can come later), `internal/version`'s cascade (§7), and `equipr add`/`equipr list`/`equipr list <source-id>`/`equipr show`.
*Done when:* `equipr add <a real marketplace repo>` and `equipr add <a real AP repo>` both work end-to-end against real GitHub repos, `equipr list` and `equipr show` render correctly for both, and version resolution correctly falls through the cascade tiers on at least one source of each kind.

**Phase 2 — Agent detection + skill/command install (no MCP yet)**
Implement `internal/agent`'s detection logic (§10.1's table) and skill/command install mechanics (§10.2's skills table, §9.4's command-to-skill normalization), `internal/ui`'s multi-select, `internal/state`'s install manifest, and `equipr install <source>/<plugin>[:<component>]` for skill/command components only.
*Done when:* installing a plugin that has skills and commands correctly places files at the right path for each of the four agents (test against real directories, not mocks, using a temp `$HOME`), commands land as `<name>/SKILL.md` everywhere, the copy/symlink mechanism matches §10.2's fixed policy per agent, and an `InstallRecord` is written for each.

**Phase 3 — MCP server install**
This is the hard part — isolate it. Implement `internal/mcpmerge` (JSON via sjson/gjson, TOML via the hand-rolled editor) and wire MCP-server components into `equipr install`.
*Done when:* installing an MCP-server component correctly merges into all four agents' native config files, a file with pre-existing unrelated content (other MCP servers, comments in the TOML case, arbitrary other top-level keys) has every byte outside the touched table/key preserved — write this as an explicit golden-file test per agent, not just an eyeball check.

**Phase 4 — Update propagation**
Implement `equipr update` per §11's six steps, including lazy plugin content re-fetch for marketplace sources and the local-modification conflict check (content hash comparison from §10.3).
*Done when:* bumping a fixture source's version and running `equipr update` re-applies to every recorded install location automatically (per the "auto re-apply" behavior confirmed for this spec — no separate apply step), a locally-modified installed file triggers the conflict prompt instead of being silently overwritten, and `--dry-run`/`apctl status`-equivalent (`equipr status`) correctly reports without touching anything.

**Phase 5 — Remove/uninstall/doctor + conflict handling polish**
Implement `equipr remove`, `equipr uninstall`, `equipr doctor` (§13), and the full `--on-conflict` flag behavior from §10.3 across install and update.
*Done when:* `equipr doctor` correctly flags a broken symlink, a target agent whose config dir disappeared, and an orphaned install record after `equipr remove` without `--purge`.

**Phase 6 — Scripting/polish**
`--json` output across `list`/`show`/`installed`, exit codes per §14, `--yes` behavior, README with real usage examples, and a final pass reconciling `equipr --help` output against the full command reference in `equipr-spec.md` §13.
*Done when:* every command in the spec's command reference exists, is documented in `--help`, and has at least one test.

### Testing bar

- Every package under `internal/mcpmerge` needs golden-file tests: fixture "before" file → apply an edit → assert the "after" file matches byte-for-byte, including for the *unrelated* content staying untouched.
- Prefer testing against real temp directories over mocking the filesystem — `equipr` is a filesystem-and-subprocess tool; mocking those away tends to hide the bugs that actually matter here.
- No network calls in unit tests. For anything touching real git/npm/HTTP fetching, either use local git fixtures (a repo created in a temp dir as part of the test) or gate real-network tests behind a build tag so `go test ./...` stays fast and hermetic by default.

---

## 3. `.goreleaser.yaml`

See the separate `.goreleaser.yaml` artifact — drop it at the repo root as-is. A few notes on the choices in it:

- Targets `linux`/`darwin`/`windows` × `amd64`/`arm64`, `CGO_ENABLED=0` throughout (nothing in the spec needs cgo, so static cross-compilation is free).
- `formats: [tar.gz]` with a `zip` override for Windows — that's the current GoReleaser v2 field name (`formats`, plural; the old singular `format` still works but is deprecated).
- Homebrew publishing is deliberately **not** included. GoReleaser v2.16 fully deprecated the old `brews` config in favor of `homebrew_casks`, which needs a separate `homebrew-tap` repo and a `HOMEBREW_TAP_TOKEN` secret — worth adding once the tool is stable enough to want a `brew install` path, not before.
- `version: 2` at the top is required — GoReleaser v1 configs are rejected without it.

## 4. GitHub Actions workflows

Two separate files, both provided as artifacts:

- **`ci.yml`** (→ `.github/workflows/ci.yml`): runs on every push/PR — `go build`, `go vet`, `go test ./...`. This is what actually enforces the testing bar above; make sure it's in place before Phase 1 starts, not bolted on at the end.
- **`release.yml`** (→ `.github/workflows/release.yml`): triggers on `v*` tag push, runs `goreleaser/goreleaser-action@v6` with `version: "~> v2"`. Needs no extra secrets beyond the automatically-provided `GITHUB_TOKEN` as long as Homebrew publishing stays out.
