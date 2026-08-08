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

- `[OPEN]` **`docs/equipr-spec.md` is MISSING.** The build brief's whole prompt
  depends on it ("the equipr spec itself": data model, commands, XDG layout,
  install/update/conflict mechanics, §6–§14). Everything below is a placeholder
  until it's provided. **Blocker — ask user.**
- `[OPEN]` The two other docs were renamed to match the brief's expected
  filenames (`agent-locations.md`, `ap-vs-marketplace.md`). `equipr-spec.md`
  still needs creating/providing.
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
