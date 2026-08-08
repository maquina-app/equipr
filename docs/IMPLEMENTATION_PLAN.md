# equipr — Implementation Plan

Full per-phase task breakdown, derived from the "Implementation phases" section of
`docs/equipr-build-brief.md`. Each phase lists concrete tasks and its Definition of
Done. Progress is tracked in `PLAN.md` (the plan manager). Read `AGENTS.md` for
constraints and gotchas before each phase.

> ⚠️ **BLOCKER**: `docs/equipr-spec.md` is missing. The brief's DoD and the
> detailed mechanics reference specific spec sections (§4 XDG layout, §5 data
> model, §6 source, §7 version, §8 fetchr, §9 commands, §10 install, §11 update,
> §13 command reference, §14 exit codes). Where a task below depends on spec
> detail not visible in the brief, the task is marked **[needs spec]** and must
> not be considered complete until `equipr-spec.md` is provided and reviewed.

---

## Phase 0 — Scaffold

**Goal:** Repo builds; `equipr --help` runs via cobra with all subcommands
stubbed (no-op, printing "not implemented"). `go vet ./...` and `go test ./...` pass.

Tasks:
- [ ] `go mod init github.com/maquina-app/equipr`; add deps (cobra, huh, xdg,
      sjson, gjson, pelletier/go-toml/v2, Masterminds/semver/v3, gofrs/flock, testify).
- [ ] Create `cmd/equipr/main.go` with cobra root command.
- [ ] Stub every subcommand: `add`, `list`, `show`, `install`, `update`,
      `remove`, `uninstall`, `doctor`, `status` (each prints "not implemented").
      **[needs spec]** — confirm full command list + flags from spec §13.
- [ ] `README.md` placeholder. `.gitignore` for the Go binary.
- [ ] Verify `go build ./...`, `go vet ./...`, `go test ./...` all pass.

**Done when:** `go build ./...` succeeds; `equipr --help` lists every command
from `equipr-spec.md` §6, §9, §10, §11, §13.

---

## Phase 1 — Data model + source add/list (no install)

**Goal:** Model, source type detection & parsing (both origin forms), git-based
fetching, version cascade, and `add`/`list`/`list <source-id>`/`show`.

Tasks:
- [ ] `internal/model`: `Source`, `Plugin`, `Component`, `InstallRecord` types. **[needs spec]** (§5)
- [ ] `internal/source`: type detection per §6.1 (marketplace vs Agent-Plugins),
      parse both origin forms per §6.2. **[needs spec]**
- [ ] `internal/fetchr`: git-based sources (clone/pull). npm/archive deferred.
- [ ] `internal/version`: the version-resolution cascade (§7). Treat non-semver
      compare failures as "differ, can't rank" not an error.
- [ ] `internal/config`: XDG path resolution, `sources.json`. **[needs spec]** (§4 layout)
- [ ] `equipr add <marketplace-repo>` and `equipr add <ap-repo>` end-to-end.
- [ ] `equipr list`, `equipr list <source-id>`, `equipr show` render correctly.
- [ ] Tests: parsing both formats, cascade fall-through (local git fixtures; no network).

**Done when:** `equipr add` works end-to-end against a real marketplace repo and a
real AP repo; `list`/`show` render for both; version resolution falls through the
cascade tiers on at least one source of each kind. (Use `maquina-app/rails-claude-code`
for the real marketplace check; build an AP-format fixture for the AP check.)

---

## Phase 3 — MCP server install  ← *(note: brief numbers it "3"; do AFTER Phase 2)*

---

## Phase 2 — Agent detection + skill/command install (no MCP)

**Goal:** Agent detection (§10.1), skill/command install mechanics (§10.2 skills
table, §9.4 command-to-skill normalization), huh multi-select, state install
manifest, `equipr install <source>/<plugin>[:<component>]` for skills/commands only.

Tasks:
- [ ] `internal/agent`: detection logic + install path/format per agent
      (claudecode.go, codex.go, opencode.go, pi.go). **[needs spec]** (§10.1 table)
- [ ] Skill install per §10.2 skills table (copy for claude-code/codex, symlink
      for opencode/pi; individual-component symlinks only). **[needs spec]**
- [ ] Command → `<name>/SKILL.md` normalization per §9.4.
- [ ] `internal/ui`: multi-select prompt (which components/agents to install).
- [ ] `internal/state`: `installs.json` read/write + flock.
- [ ] `equipr install <source>/<plugin>[:<component>]` for skill/command components.
- [ ] Tests against real temp dirs (fake `$HOME`), not mocks.

**Done when:** installing a plugin with skills+commands places files at the right
path for each of the four agents (test against real dirs using temp `$HOME`);
commands land as `<name>/SKILL.md` everywhere; copy/symlink mechanism matches
§10.2 per agent; an `InstallRecord` written for each.

---

## Phase 3 — MCP server install (the hard part, isolated)

**Goal:** `internal/mcpmerge` (JSON via sjson/gjson, TOML via hand-rolled editor)
wired into `equipr install` for MCP-server components.

Tasks:
- [ ] `internal/mcpmerge`: JSON single-key editor (sjson write / gjson read).
- [ ] `internal/mcpmerge`: hand-rolled TOML table editor (locate
      `[mcp_servers.<name>]`, replace only that table's lines). **[needs spec]** (§10.3 / Codex shape)
- [ ] Golden-file tests per agent: before → edit → after byte-for-byte, unrelated
      content untouched (incl. TOML comments, other servers, arbitrary top-level keys).
- [ ] Wire MCP components into `equipr install`.
- [ ] Tests: JSON (claude.json, opencode.json, mcp.json) + TOML (codex config.toml).

**Done when:** installing an MCP-server component merges into all four agents'
native config files; pre-existing unrelated content has every byte outside the
touched table/key preserved (explicit golden-file test per agent).

---

## Phase 4 — Update propagation

**Goal:** `equipr update` per §11's six steps; lazy content re-fetch for
marketplace sources; local-modification conflict check (§10.3 hash compare).

Tasks:
- [ ] `equipr update` per §11 six steps. **[needs spec]** (§11)
- [ ] Lazy plugin content re-fetch for marketplace sources.
- [ ] Local-modification conflict check (content hash comparison, §10.3).
- [ ] Auto re-apply to every recorded install location (no separate apply step).
- [ ] `--dry-run` and `equipr status` report correctly without touching anything.
- [ ] Tests: bump fixture version → update re-applies everywhere; locally-modified
      installed file triggers conflict prompt; dry-run/status mutate nothing.

**Done when:** bumping a fixture source's version and running `equipr update`
re-applies to every recorded install location automatically; a locally-modified
installed file triggers the conflict prompt instead of silent overwrite;
`--dry-run`/`equipr status` correctly report without touching anything.

---

## Phase 5 — Remove/uninstall/doctor + conflict handling polish

**Goal:** `remove`, `uninstall`, `doctor` (§13), full `--on-conflict` behavior (§10.3)
across install and update.

Tasks:
- [ ] `equipr remove` (source) and `equipr uninstall` (plugin/component).
- [ ] `equipr doctor` (§13). **[needs spec]** (§13)
- [ ] Full `--on-conflict` flag behavior (§10.3) across install and update.
- [ ] `--purge` semantics for remove. **[needs spec]**
- [ ] Tests: doctor flags a broken symlink; a target agent whose config dir
      disappeared; an orphaned install record after `remove` without `--purge`.

**Done when:** `equipr doctor` correctly flags a broken symlink, a target agent
whose config dir disappeared, and an orphaned install record after `equipr remove`
without `--purge`.

---

## Phase 6 — Scripting/polish

**Goal:** `--json` output across `list`/`show`/`installed`; exit codes (§14);
`--yes`; README with real usage; final `--help` reconciliation against spec §13.

Tasks:
- [ ] `--json` output for `list`/`show`/`installed`.
- [ ] Exit codes per §14. **[needs spec]** (§14)
- [ ] `--yes` behavior (skip confirmations).
- [ ] README with real usage examples.
- [ ] Reconcile `equipr --help` against full command reference in spec §13.
- [ ] Ensure every command in the spec reference exists, is documented in `--help`,
      and has at least one test.

**Done when:** every command in the spec's command reference exists, is documented
in `--help`, and has at least one test.
