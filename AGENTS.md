# AGENTS.md — equipr working notes for agents

This file is the living log of decisions, gotchas, and traps discovered while
building `equipr`. Read it at the start of every session. **Do not delete
entries** — append new ones and mark status (`[OPEN]` / `[RESOLVED]`).

## Working environment

- **Module path:** `github.com/maquina-app/equipr`
- **Go version in go.mod:** `go 1.23` (broad compatibility). Local toolchain is
  newer (go1.26.x) — fine for local dev, CI uses `go-version: stable`.
- **Fake `$HOME` for testing:** `./sandbox/` in this repo. Never test installs
  against the real `$HOME`. Tests must set `HOME`/`XDG_*` to a temp dir
  (prefer `t.TempDir()` inside `sandbox` or under the test itself).
- **Test source repo:** `https://github.com/maquina-app/rails-claude-code` — a
  **Claude Code marketplace**: root `.claude-plugin/marketplace.json` with
  plugins each having `.claude-plugin/plugin.json` + `skills/` + `commands/`.
  Use it for real end-to-end `add`/`install` verification (Phase 1–2). For
  hermetic tests, build local git fixtures in `t.TempDir()`.

## Critical constraints (from equipr-build-brief.md)

1. **Never register as a native plugin** inside any target agent. Only write to
   each agent's personal/global config surfaces (personal skills folder, global
   MCP config). No `/plugin`, no npm-global, no agent-native shortcut.
2. **Never touch a config key you don't own.** Every write into a shared agent
   config (`~/.claude.json`, `~/.codex/config.toml`,
   `~/.config/opencode/opencode.json`, `~/.config/mcp/mcp.json`) is a targeted
   single-key merge. Every other byte must stay unchanged.
3. **No TUI** — flag-driven CLI, small inline prompts only (`charmbracelet/huh`).
4. **XDG layout exactly as in spec §4.** Don't invent a directory scheme.
5. **Copy vs symlink policy is fixed per agent** (spec §10.2): copy for
   `claude-code`/`codex`, symlink for `opencode`/`pi` (individual-component
   symlinks only, never a whole-directory symlink). `--mechanism` is an explicit
   override flag, not the default logic.

## Tech stack (fixed — do not substitute without asking)

- CLI `spf13/cobra`; prompts `charmbracelet/huh`; XDG `adrg/xdg`
- JSON surgical edits: `tidwall/sjson` (write) + `tidwall/gjson` (read)
- TOML writes: **hand-rolled** surgical text editor (locate `[mcp_servers.<name>]`
  header, replace only that table's lines). `pelletier/go-toml/v2` for READ ONLY.
- Git → shell out to system `git` via `os/exec` (inherit credentials). No Go git lib.
- npm → shell out to `npm pack`. Archives → stdlib `net/http` + `archive/zip`.
- Semver `Masterminds/semver/v3`; file locking `gofrs/flock`; tests stdlib + `stretchr/testify`.

## Repo layout (from brief)

```
cmd/equipr/main.go
internal/model      # Source, Plugin, Component, InstallRecord
internal/source     # add/update, marketplace vs AP detection & parsing
internal/fetchr     # git clone/pull, npm pack, archive download (name avoids stdlib "fetch")
internal/version    # version resolution cascade
internal/agent      # per-agent detection + install path/format (one file per agent)
internal/mcpmerge   # surgical JSON/TOML single-key editors (HIGHEST-RISK — tests first)
internal/install    # install/uninstall/update orchestration, conflict handling
internal/state      # installs.json read/write, flock locking
internal/config     # XDG resolution, sources.json, config.toml
internal/ui         # huh-based prompts
```

## Testing bar (from brief)

- `internal/mcpmerge` **must** have golden-file tests per agent: before → apply
  edit → assert after matches byte-for-byte (unrelated content untouched).
- Prefer real temp dirs over mocking the filesystem.
- No network calls in unit tests. Local git fixtures or gate real-network tests
  behind a build tag so `go test ./...` stays fast and hermetic.

## Gotchas / traps log

- `[RESOLVED]` `sandbox/` must stay untracked — it contains cloned git repos and
  the built binary. It's gitignored; never `git add -A` blindly without
  confirming sandbox/ is ignored. Use `./sandbox/home`, `./sandbox/config`,
  `./sandbox/state`, `./sandbox/cache` as the fake $HOME/XDG dirs.
- `[RESOLVED 2026-08]` **`docs/equipr-spec.md` does not exist and will not be
  provided.** The build brief (`docs/equipr-build-brief.md`) IS the authoritative
  functional spec. Extract all spec detail from it; where it's thin, make
  reasonable choices, implement them, and flag the decision in AGENTS.md + the
  commit. The two other docs were renamed to the brief's filenames
  (`agent-locations.md`, `ap-vs-marketplace.md`).

## Spec detail recovered from the build brief (source of truth)

- **Commands:** add, list, list <source-id>, show, install
  <source>/<plugin>[:<component>], update, remove, uninstall, doctor, status.
  Flags seen in brief: `--mechanism`, `--on-conflict`, `--dry-run`, `--purge`,
  `--json`, `--yes`, `--scope` (implied by docs' install scopes).
- **XDG layout (§4):** `$XDG_STATE_HOME/equipr/equipr.lock`;
  `installs.json` + `sources.json` live under the equipr state dir; `config.toml`
  under the config dir. Resolve via `adrg/xdg`.
- **Data model (§5):** `Source`, `Plugin`, `Component`, `InstallRecord`.
- **Source types (§6):** marketplace vs Agent-Plugins (AP); two origin forms
  (§6.2). Detection per §6.1.
- **Version cascade (§7):** plugin.json → marketplace entry → git SHA → archive
  digest → `unknown`. Comparison failures on non-semver = "differ, can't rank",
  not an error.
- **Fetch (§8):** git clone/pull, npm pack, archive download.
- **§9.4:** commands normalize to `<name>/SKILL.md` everywhere.
- **§10.2:** COPY for claude-code/codex, SYMLINK for opencode/pi (individual-
  component symlinks only, never whole-dir). `--mechanism` is an explicit override.
- **§10.3:** local-modification conflict check via content hash comparison;
  `--on-conflict` flag across install+update.
- **§11:** update does 6 steps, auto re-applies to every recorded install
  (no separate apply step); lazy re-fetch for marketplace sources.
- **§13:** doctor flags broken symlink / vanished agent config dir / orphaned
  install record (after remove without `--purge`).
- **§14:** defined exit codes (exact numbers not given in brief — pick sensible
  ones and document).
- `[RESOLVED]` `docs/ci.yml`/`release.yml` moved to `.github/workflows/`.
- Whole-directory symlinks are unreliable for Claude Code and Codex skills;
  individual per-skill symlinks work everywhere. OpenCode & Pi dereference at
  any depth. (Relevant to §10.2 symlink policy for opencode/pi.)
- Claude Code/Codex = COPY mechanism, OpenCode/Pi = SYMLINK mechanism (per §10.2).
- OpenCode MCP uses `mcp` key with `type` (`"local"`/`"remote"`), `command` as an
  array — NOT Claude's `mcpServers`/string-inference shape.
- Codex TOML is the only target with no `sjson` equivalent → hand-rolled editor.
- Manifest path differs: AP = `plugin.json` at root; Claude Code = `.claude-plugin/plugin.json`.
  equipr must bridge both when parsing AP plugins.
- Testing repo's plugins use `.claude-plugin/` layout (Claude Code native). For
  AP-format fixtures, build local ones.

## Commit cadence

Commit at each phase checkpoint (and meaningful sub-step). Commit messages
should reference the phase (e.g. `Phase 1: source add/list`). Keep the working
tree clean between phases.

---

## HANDOFF — continue from Phase 3 (MCP merge)

**Where we are (all committed, `go vet`/`go test -race` green):** Phases 0
(scaffold), 1 (model/source/fetchr/version/config + add/list/show), 2
(agent/skill-command install/state/ui/install orchestration) are DONE.

**How to verify current state:**
```
go build ./... && go vet ./... && go test ./... -race -count=1
```
Sanity check end-to-end (fake $HOME):
```
rm -rf sandbox/home sandbox/config sandbox/state sandbox/cache
mkdir -p sandbox/home/.claude sandbox/home/.codex sandbox/home/.config/opencode sandbox/home/.pi/agent
HOME=$PWD/sandbox/home XDG_CONFIG_HOME=$PWD/sandbox/config XDG_STATE_HOME=$PWD/sandbox/state XDG_CACHE_HOME=$PWD/sandbox/cache \
  go run ./cmd/equipr add https://github.com/maquina-app/rails-claude-code
HOME=$PWD/sandbox/home ... go run ./cmd/equipr install rails-claude-code/maquina-ui-standards:ui -a claude-code -a opencode
```

**Next: Phase 3 — MCP server install (isolated, the hard part).** See
docs/IMPLEMENTATION_PLAN.md. Build `internal/mcpmerge`:

- **JSON surgical editor:** `tidwall/sjson` (write) + `tidwall/gjson` (read).
  Single-key merge into `~/.claude.json` (`mcpServers`), `~/.config/opencode/opencode.json`
  (`mcp`, `type` field, `command` as array), `~/.config/mcp/mcp.json`
  (`mcpServers`). Every other byte must stay unchanged.
- **TOML surgical editor:** hand-rolled — locate `[mcp_servers.<name>]` header,
  replace only that table's lines (up to next `[` header or EOF). For Codex
  `~/.codex/config.toml`. `pelletier/go-toml/v2` is READ-ONLY only.
- **Golden-file tests per agent** (before → edit → after byte-for-byte, unrelated
  content + TOML comments preserved). Highest-risk package — tests first.
- Wire MCP components into `equipr install` (currently install.Run skips
  `ComponentMCP`). `agent` package needs MCP config-file paths per agent.
- Model already parses `mcp.json` into `model.MCPEntry`; `source` already reads
  it. MCP install needs a new `internal/mcpmerge` + an agent MCP config writer.
- Test fixtures: build plugin dirs with `mcp.json` (AP form) in `t.TempDir()`;
  real agent config files with pre-existing unrelated content.

**Key decisions made so far (don't relitigate unless asked):** module path
`github.com/maquina-app/equipr`; build brief is the spec (no equipr-spec.md);
agent detection = config-dir existence under $HOME; `sandbox/` is gitignored;
installs.json under state dir; records carry content hash for Phase 4 conflicts.
