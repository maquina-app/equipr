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
- `[RESOLVED 2026-08 Phase 4]` **§11's exact "six update steps" are not spelled
  out anywhere** (no equipr-spec.md). I reconstructed them as: 1 lock → 2 load
  records+sources → 3 lazy re-fetch (only sources with records; marketplace
  git-pull, AP local dirs re-scanned or git-pulled if they are repos) → 4 reload
  metadata + §10.3 conflict check → 5 auto re-apply every recorded component
  (no separate apply step) → 6 persist, unless `--dry-run`. Flagged; not
  relitigated.
- `[RESOLVED Phase 4]` **`--dry-run` still performs the lazy source re-fetch**
  (it git-pulls the equipr-owned cache clone so it can report "would update
  v1→v2") but writes nothing to installs.json / sources.json / agent skills /
  agent configs and never prompts. `equipr status` is fully read-only (never
  fetches, never writes). This is the pragmatic reading of the brief's "report
  without touching anything"; flagged.
- `[RESOLVED Phase 4]` **Conflict detection is mechanism-aware.** For copy
  (claude-code/codex) compare hash(installed target) vs record.Hash (§10.3). For
  symlink (opencode/pi) the target IS the source, so its content changes whenever
  the source updates — a content-hash compare would false-positive on every
  update. A symlink target is instead considered locally-modified only when the
  user detached it (replaced the symlink with a real dir/file).
- `[RESOLVED Phase 4]` **`hashOf` must resolve symlinks before hashing.**
  os.Lstat reports a symlink as "not a dir", so hashing a symlinked skill dir
  read it as an empty file. `hashOf` now follows the symlink (EvalSymlinks) and
  recurses.
- `[RESOLVED Phase 4]` **MCP records are not conflict-checked on update.**
  Re-applying an MCP server is a targeted single-key merge (only touches our
  key); a whole-file hash compare would false-positive on unrelated config
  edits. So MCP components re-merge idempotently without a conflict prompt.
  `status` reports MCP as ok/missing by checking the config file still contains
  the server name (advisory text check).
- `[RESOLVED Phase 4]` **Components removed upstream become `obsolete`**: update
  drops their install record and reports it, but leaves any installed files in
  place (cleanup is `uninstall`/`doctor`, Phase 5).

## Phase 5 decisions (flagged — see HANDOFF.md for detail)

- `[RESOLVED Phase 5]` **`remove` vs `uninstall` split**: `remove <source-id>`
  removes a source from sources.json. Without `--purge` it leaves install records
  (orphaned) and installed files in place so `doctor` can flag them (§13). With
  `--purge` it also drops the source's records, removes the installed targets
  (including MCP config keys via `agent.RemoveMCP`), and deletes the cached
  clone (`LocalDir`). `uninstall <source>/<plugin>[:<component>]` removes a
  plugin/component's installed files + records and works purely from
  installs.json, so it succeeds even after the source was removed.
- `[RESOLVED Phase 5]` **MCP removal is a surgical single-key deletion**, the
  mirror of install: `mcpmerge.DeleteJSON` (sjson `DeleteBytes`) + hand-rolled
  `DeleteTOMLTable` (removes the table + surrounding blank separators, returns
  an empty doc when the file becomes blank). `agent.RemoveMCP` routes per agent.
  sjson leaves an empty parent object (`"mcpServers":{}`) when the last server
  is removed — valid, harmless, accepted.
- `[RESOLVED Phase 5]` **`--on-conflict` is now threaded through `install.Run`**
  (it used to always overwrite). It shares one `resolvePolicy` resolver with
  update. A skipped install conflict **keeps the prior record** (mirrors update's
  ChangeConflictSkipped) rather than dropping it. Pre-install detection uses new
  `agent.TargetPath`; MCP is excluded (targeted merge is idempotent).
- `[RESOLVED Phase 5]` **doctor is read-only** and checks the three §13 cases:
  orphaned-record (source no longer registered), vanished-config-dir (the agent's
  ConfigDir is gone), broken-symlink (a recorded symlink's Readlink destination
  no longer exists). CLI prints issues but exits 0 (exit codes are Phase 6).

## Phase 6 decisions (flagged — see HANDOFF.md for detail)

- `[RESOLVED Phase 6]` **Exit codes (§14)** — the brief gives no exact numbers, so
  these are equipr's documented choice (also in README + `equipr --help`):
  `0` ok · `1` generic/usage · `2` not found · `3` conflict · `4` environment
  (HOME unset / no agents) · `5` doctor found issues. Mapping lives in
  `cmd/equipr/exitcode.go` + `internal/errcode` sentinels (`ErrNotFound`,
  `ErrConflict`), wrapped at the point of error in the `install` package. This
  resolves the Phase 5 note that doctor still exited 0: **`doctor` now exits 5**
  when it finds issues (still prints issues, still read-only).
- `[RESOLVED Phase 6]` **`--json` output** on `list`, `show`, `status`, and
  `doctor` (doctor is a bonus beyond the stated list/show/status). `StatusEntry`
  and `DoctorIssue` gained json tags; `sourceSummary`/`pluginSummary` are the
  list/show payloads. `list`/`show` not-found errors map to exit 2 via
  `errNotFound`.
- `[RESOLVED Phase 6]` **`--yes` / `-y`** is a global persistent flag. On install
  it installs into all detected agents (no multi-select) and all components
  (no prompt); on install+update it auto-resolves conflict prompts as
  **overwrite** — but only when `--on-conflict` was NOT explicitly set
  (`cmd.Flags().Changed`). An explicit `--on-conflict=fail`/`skip` still wins.
- `[RESOLVED Phase 6]` **Testing the CLI**: cmd tests drive the real cobra root
  (`newRootCmd().Execute()`) with a fake $HOME and overridden XDG vars. Because
  adrg/xdg caches base dirs at init, cmd tests override the exported
  `xdg.ConfigHome`/`StateHome`/`CacheHome` vars directly (see gotcha above), and
  use `t.Setenv("HOME", ...)` (read dynamically). Every one of the 9 commands
  now has at least one test.
- `[RESOLVED Phase 6]` Removed the unused `stubbed()` helper from `main.go`;
  root sets `SilenceErrors`/`SilenceUsage` so `main` prints once and can exit
  with the mapped code.

## Phase 7 decisions (flagged — see HANDOFF.md for detail)

- `[RESOLVED Phase 7]` **`add` now accepts npm and archive origins** (the §8
  fetch methods deferred since Phase 1). `model.OriginKind` (`git`/`npm`/`archive`)
  + `Source.Kind` (persisted; empty = legacy git). `source.DetectOrigin` classifies
  §6.2 origins by heuristic (documented in README): explicit `npm:` prefix → npm;
  `.zip`/`.tar.gz`/`.tgz` URL → archive; `://`, `git@`, `.git` → git; an existing
  dir is git unless it has `package.json` and no `.git` (→ npm); a bare name is npm.
  `IDFromOrigin` strips `.zip`/`.tar.gz`/`.tgz` so IDs stay clean (`pkg-1.0.0.zip`
  → `pkg-1.0.0`).
- `[RESOLVED Phase 7]` **npm fetch** shells out to `npm pack <spec> --json
  --pack-destination <tmp>`, parses `filename` from the JSON array, and extracts
  the tarball (a leading `npm:` is stripped before passing to npm). A local package
  dir (`package.json`, no `.git`) is classified npm and packed with `npm pack
  <dir>` — no network. Version comes from the manifest cascade (git SHA is "" for
  npm/archive).
- `[RESOLVED Phase 7]` **archive fetch** uses only stdlib (`net/http` +
  `archive/zip`/`archive/tar` + `compress/gzip`), dispatching on URL extension.
  Both extractors strip a single common top-level directory (npm's `package/` or
  a `pkg-1.0.0/` release wrapper) via a `stripPrefix` heuristic; tar.gz entries
  are buffered in memory first so the prefix can be computed from the streaming
  tar reader (fine — plugin archives are small).
- `[RESOLVED Phase 7]` **Failed re-fetch leaves the cache untouched**: npm/archive
  download to a temp first and only reset `dest` right before extraction, so a
  failed `update` re-fetch falls back to the existing content instead of wiping it.
- `[RESOLVED Phase 7]` `update`'s `refetchSource` now keys on `src.Kind` first
  (npm/archive re-fetch from origin), then falls back to the existing
  git-based marketplace/plugin logic for `Kind == ""` (legacy sources).

## Phase 8 decisions (flagged — see HANDOFF.md for detail)

- `[RESOLVED Phase 8]` **Releases are manual, not CI**. The old
  `.github/workflows/release.yml` was removed. `.goreleaser.yaml` mirrors
  `maquina-app/recuerd0-cli`: cross-platform binaries (darwin ad-hoc codesigned
  via `scripts/sign-darwin.sh` so they run on Apple Silicon), archives,
  `checksums.txt`, a Homebrew cask pushed to `maquina-app/homebrew-tap`, nfpm
  deb/rpm, and `install.sh` as a Release asset. Cut from a Mac with
  `HOMEBREW_TAP_TOKEN=$(gh auth token) GITHUB_TOKEN=$(gh auth token) goreleaser
  release --clean`; the full procedure is in `docs/RELEASING.md`. `main.go`
  declares `commit`/`date` vars for the goreleaser `-X` ldflags.
- `[RESOLVED Phase 8]` **`--json` now covers the mutating commands too**
  (`add`/`install`/`uninstall`/`remove` + the existing `list`/`show`/`status`/
  `doctor`/`update`). To keep stdout parseable, `add`'s "Fetching" progress line
  moved to stderr (`cmd.PrintErrf`). `sourceSummary` gained `kind`.
- `[RESOLVED Phase 8]` **Archive download sniffs magic bytes** (zip `PK\x03\x04`,
  gzip `\x1f\x8b`) before falling back to the URL extension, so a mislabeled
  `.zip`/`.tar.gz` still extracts.
- `[RESOLVED Phase 8]` **Source integrity is an equipr extension beyond §13**: a
  `Source.Digest` (sha256 over the fetched tree excluding `.git`, via
  `source.TreeDigest`) is recorded at add/update, and `doctor` gained a 4th case,
  `modified-cache`, flagging a registered source whose cache dir no longer
  matches. Sources added before digests existed (empty `Digest`) are skipped, so
  it's backward compatible.

- `[RESOLVED Phase 6]` **Never `find /` or grep the whole disk** to locate module
  sources or anything else. Resolve the module cache once with `go env GOMODCACHE`
  and read under that path only (e.g. `$GOMODCACHE/github.com/adrg/xdg@v0.5.3/`).
  `find /` / `grep -r /` scan the entire filesystem (minutes of I/O, huge output,
  permission errors) and are unacceptable. Same rule for locating adrg/xdg's
  behavior when planning tests: read the specific file under `$GOMODCACHE`.
- `[RESOLVED Phase 6]` **adrg/xdg caches the base dirs at package `init()`**: its
  exported `ConfigHome`/`StateHome`/`CacheHome` are package-level vars populated
  from env at startup, so `t.Setenv`/`os.Setenv` in a test body does NOT move
  them. To redirect paths in `cmd` tests, override the exported vars directly
  (save old value, set to a temp dir, restore with `defer`). `$HOME` is read
  dynamically (`os.Getenv`) and is fine to set via `t.Setenv`.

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

## HANDOFF — Phases 0–8 complete

**Where we are (all committed, `go vet`/`go test -race` green, gofmt clean):**
Phases 0–8 are DONE. Phase 8 added manual goreleaser releases (Homebrew cask,
mirroring recuerd0-cli; no release CI), `update --json` + `--json` on the
mutating commands, archive magic-byte sniffing, source-integrity digests
(`doctor` `modified-cache`), an `examples/` folder, and shell-completion docs.
The full goreleaser snapshot pipeline was validated locally.

**How to verify current state:**
```
go build ./... && go vet ./... && go test ./... -race -count=1
# release config + full pipeline dry-run:
goreleaser check && make release-snapshot
```

**Releases are manual** — see `docs/RELEASING.md` for the procedure.
Sanity check end-to-end (fake $HOME, local AP git fixture):
```
# fixture must be a git repo (`add` clones it)
git init -b main sandbox/fixture
printf '{"name":"demo","version":"1.0.0"}' > sandbox/fixture/plugin.json
mkdir -p sandbox/fixture/skills/demo && printf '# demo\nv1\n' > sandbox/fixture/skills/demo/SKILL.md
(cd sandbox/fixture && git add -A && git -c user.email=t@e.dev -c user.name=t commit -qm v1)
rm -rf sandbox/home sandbox/config sandbox/state sandbox/cache
mkdir -p sandbox/home/.claude sandbox/home/.codex sandbox/home/.config/opencode sandbox/home/.pi/agent
export HOME=$PWD/sandbox/home XDG_CONFIG_HOME=$PWD/sandbox/config \
       XDG_STATE_HOME=$PWD/sandbox/state XDG_CACHE_HOME=$PWD/sandbox/cache
./equipr add $PWD/sandbox/fixture
./equipr install fixture/demo:demo -a claude-code -a pi
./equipr status
./equipr doctor          # No issues found
./equipr remove fixture
./equipr doctor          # 2 orphaned-record
./equipr uninstall fixture/demo
./equipr remove fixture --purge   # only if re-added; drops records + files + cache
# re-add+reinstall, edit a target, then:
./equipr install ... --on-conflict=skip|overwrite|fail
```
Gotcha: `sandbox/` gets a read-only module cache under `sandbox/home` (go run).
Before reusing: `chmod -R u+w sandbox && rm -rf sandbox/home ...`. `sandbox/` is
gitignored — never `git add -A` blindly.

**Next: Phase 6 — scripting/polish.** See docs/IMPLEMENTATION_PLAN.md:
`--json` output across list/show/status; exit codes (§14); `--yes`; README with
real usage; reconcile `equipr --help` against spec §13; ensure every command
has at least one test.

**Key decisions made so far (don't relitigate unless asked):** module path
`github.com/maquina-app/equipr`; build brief is the spec (no equipr-spec.md);
agent detection = config-dir existence under $HOME; `sandbox/` is gitignored;
installs.json under state dir; records carry content hash for conflicts; MCP
mechanism is a new `config` mechanism; sjson inserts/deletes new JSON keys
surgically (valid; unrelated bytes preserved; a last key leaves an empty parent
object); update = six steps (reconstructed, flagged); `--dry-run` re-fetches
cache but writes nothing; conflict detection is mechanism-aware (copy=hash,
symlink=detached); MCP records skip the conflict prompt; upstream-removed
components become `obsolete`; remove-without-purge leaves orphaned records for
doctor; skipped install conflicts keep the prior record.
