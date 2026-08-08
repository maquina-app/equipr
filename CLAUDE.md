# CLAUDE.md — equipr working notes for agents

> `AGENTS.md` is a **symlink** to this file — edit `CLAUDE.md` only. This is the
> living log of decisions, gotchas, and traps discovered while building
> `equipr`. Read it at the start of every session. **Do not delete entries** —
> append new ones and mark status (`[OPEN]` / `[RESOLVED]`).

## Working environment

- **Module path:** `github.com/maquina-app/equipr`
- **Go version in go.mod:** `go 1.23` (broad compatibility). Local toolchain is
  newer (go1.26.x) — fine for local dev, CI uses `go-version: stable`.
- **Fake `$HOME` for testing:** `./sandbox/` in this repo. Never test installs
  against the real `$HOME`. Tests must set `HOME`/`XDG_*` to a temp dir
  (prefer `t.TempDir()` inside `sandbox` or under the test itself).
- **Real marketplace for e2e checks:** `https://github.com/coreyhaines31/marketingskills`
  (a Claude Code marketplace: root `.claude-plugin/marketplace.json`, plugin
  `marketing-skills` with ~49 skills). Also
  `https://github.com/maquina-app/rails-claude-code`. For hermetic tests, build
  local git fixtures in `t.TempDir()`.

## Critical constraints

1. **Never register as a native plugin** inside any target agent. Only write to
   each agent's personal/global config surfaces (personal skills folder, global
   MCP config). No `/plugin`, no npm-global, no agent-native shortcut.
2. **Never touch a config key you don't own.** Every write into a shared agent
   config (`~/.claude.json`, `~/.codex/config.toml`,
   `~/.config/opencode/opencode.json`, `~/.config/mcp/mcp.json`) is a targeted
   single-key merge. Every other byte must stay unchanged.
3. **No TUI** — flag-driven CLI, small inline prompts only (`charmbracelet/huh`).
4. **XDG layout exactly as specified** (§4). Don't invent a directory scheme.
5. **Copy vs symlink policy is fixed per agent** (§10.2): copy for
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

## Repo layout

```
cmd/equipr/main.go
internal/model      # Source, Plugin, Component, InstallRecord
internal/source     # add/update, origin-kind detection, marketplace vs AP parsing
internal/fetchr     # git clone/pull, npm pack, archive download (name avoids stdlib "fetch")
internal/version    # version resolution cascade
internal/agent      # per-agent detection + install path/format (one file per agent)
internal/mcpmerge   # surgical JSON/TOML single-key editors (HIGHEST-RISK — tests first)
internal/install    # install/uninstall/update orchestration, conflict handling
internal/state      # installs.json read/write, flock locking
internal/config     # XDG resolution, sources.json, config.toml
internal/ui         # huh-based prompts
internal/errcode    # sentinel errors mapped to exit codes
scripts/            # sign-darwin.sh, install.sh (release support)
examples/           # ready-to-use AP + marketplace manifests
```

## Testing bar

- `internal/mcpmerge` **must** have golden-file tests per agent: before → apply
  edit → assert after matches byte-for-byte (unrelated content untouched).
- Prefer real temp dirs over mocking the filesystem.
- No network calls in unit tests. Local git fixtures, or gate real-network tests
  behind a build tag so `go test ./...` stays fast and hermetic.

## Release procedure (manual — no release CI)

Releases are cut **manually and locally from a Mac** with GoReleaser
(`.goreleaser.yaml`, mirrors `maquina-app/recuerd0-cli`). The old
`.github/workflows/release.yml` was removed — nothing publishes automatically.

Produces: `equipr-<os>-<arch>` archives (darwin/linux/windows × amd64/arm64),
`checksums.txt`, `install.sh`, `.deb`/`.rpm` (nfpm), and a Homebrew **cask**
pushed to `maquina-app/homebrew-tap`. macOS binaries are ad-hoc codesigned
(`scripts/sign-darwin.sh`) so they run on Apple Silicon — hence the Mac.

Prerequisites (one-time): `brew install goreleaser` and `gh auth login`.

Validate / dry-run before publishing:

```sh
make test                 # or: go test ./... -race -count=1
go fmt ./...              # gofmt may realign; commit the result
make release-check        # or: goreleaser check
make release-snapshot     # or: goreleaser release --snapshot --clean (no publish)
```

Cut a real release:

```sh
# 1. Write + commit the release notes first (see below) — docs/releases/vX.Y.Z.md
# 2. Tag and push — the version is stamped from the tag
git tag vX.Y.Z && git push origin vX.Y.Z
# 3. Build and publish the Release, packages, and Homebrew cask
HOMEBREW_TAP_TOKEN=$(gh auth token) GITHUB_TOKEN=$(gh auth token) goreleaser release --clean
# 4. Attach the notes — GoReleaser publishes an empty release body
gh release edit vX.Y.Z --notes-file docs/releases/vX.Y.Z.md
# 5. Verify: assets present, not a draft, body populated
gh release view vX.Y.Z
```

- `GITHUB_TOKEN` needs `contents:write` on `maquina-app/equipr` (publishes here).
- `HOMEBREW_TAP_TOKEN` needs `contents:write` on `maquina-app/homebrew-tap`
  (pushes the cask cross-repo). A `gh` token with `repo` scope covers both.

Release notes are hand-written (`docs/releases/vX.Y.Z.md`); changelog generation
is disabled, so step 4 is required or the release ships with an empty body.

## Gotchas / traps log

- `[RESOLVED]` `sandbox/` must stay untracked — it contains cloned git repos and
  the built binary. It's gitignored; never `git add -A` blindly without
  confirming sandbox/ is ignored. Use `./sandbox/home`, `./sandbox/config`,
  `./sandbox/state`, `./sandbox/cache` as the fake $HOME/XDG dirs.
- `[RESOLVED 2026-08]` The original spec files (`equipr-spec.md`, `agent-locations.md`,
  `ap-vs-marketplace.md`, `equipr-build-brief.md`) are consolidated into this log
  and the `docs/` folder is **gitignored** — it lives on disk for local reference
  but is not committed. The spec detail is embedded below ("Spec detail,
  embedded"). Where a spec point was thin, the decision made is flagged here and
  in the commit.
- `[RESOLVED Phase 4]` **§11's exact "six update steps" are not spelled out
  anywhere.** Reconstructed as: 1 lock → 2 load records+sources → 3 lazy re-fetch
  (only sources with records; marketplace git-pull, AP local dirs re-scanned or
  git-pulled if repos) → 4 reload metadata + §10.3 conflict check → 5 auto
  re-apply every recorded component (no separate apply step) → 6 persist, unless
  `--dry-run`. Flagged; not relitigated.
- `[RESOLVED Phase 4]` **`--dry-run` still performs the lazy source re-fetch**
  (git-pulls the equipr cache clone to report "would update v1→v2") but writes
  nothing to installs.json / sources.json / agent skills / agent configs and
  never prompts. `equipr status` is fully read-only (never fetches, never writes).
- `[RESOLVED Phase 4]` **Conflict detection is mechanism-aware.** For copy
  (claude-code/codex) compare hash(installed target) vs record.Hash (§10.3). For
  symlink (opencode/pi) the target IS the source, so its content changes whenever
  the source updates — a content-hash compare would false-positive on every
  update. A symlink target is considered locally-modified only when the user
  detached it (replaced the symlink with a real dir/file).
- `[RESOLVED Phase 4]` **`hashOf` must resolve symlinks before hashing.**
  os.Lstat reports a symlink as "not a dir", so hashing a symlinked skill dir
  read it as an empty file. `hashOf` follows the symlink (EvalSymlinks) and recurses.
- `[RESOLVED Phase 4]` **MCP records are not conflict-checked on update.**
  Re-applying an MCP server is a targeted single-key merge (only touches our key);
  a whole-file hash compare would false-positive on unrelated edits. So MCP
  components re-merge idempotently without a conflict prompt. `status` reports
  MCP as ok/missing by checking the config file still contains the server name.
- `[RESOLVED Phase 4]` **Components removed upstream become `obsolete`**: update
  drops their install record and reports it, but leaves installed files in place
  (cleanup is `uninstall`/`doctor`).
- `[RESOLVED Phase 6]` **Never `find /` or grep the whole disk** to locate module
  sources or anything else. Resolve the module cache once with `go env GOMODCACHE`
  and read under that path only (e.g. `$GOMODCACHE/github.com/adrg/xdg@v0.5.3/`).
  `find /` / `grep -r /` scan the entire filesystem (minutes of I/O, huge output,
  permission errors) and are unacceptable.
- `[RESOLVED Phase 6]` **adrg/xdg caches the base dirs at package `init()`**: its
  exported `ConfigHome`/`StateHome`/`CacheHome` are package-level vars populated
  from env at startup, so `t.Setenv`/`os.Setenv` in a test body does NOT move
  them. To redirect paths in `cmd` tests, override the exported vars directly
  (save old value, set to a temp dir, restore with `defer`). `$HOME` is read
  dynamically (`os.Getenv`) and is fine to set via `t.Setenv`.

## Decisions by phase

### Phase 5 — remove / uninstall / doctor + conflicts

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
  `DeleteTOMLTable` (removes the table + surrounding blank separators, returns an
  empty doc when the file becomes blank). `agent.RemoveMCP` routes per agent.
  sjson leaves an empty parent object (`"mcpServers":{}`) when the last server is
  removed — valid, harmless, accepted.
- `[RESOLVED Phase 5]` **`--on-conflict` is threaded through `install.Run`** (it
  used to always overwrite). It shares one `resolvePolicy` resolver with update.
  A skipped install conflict **keeps the prior record** (mirrors update's
  ChangeConflictSkipped) rather than dropping it. Pre-install detection uses
  `agent.TargetPath`; MCP is excluded (targeted merge is idempotent).
- `[RESOLVED Phase 5]` **doctor is read-only** and checks the three §13 cases:
  orphaned-record (source no longer registered), vanished-config-dir (the agent's
  ConfigDir is gone), broken-symlink (a recorded symlink's Readlink destination
  no longer exists).

### Phase 6 — scripting / polish

- `[RESOLVED Phase 6]` **Exit codes (§14)** — the brief gives no exact numbers, so
  these are equipr's documented choice (also in README + `equipr --help`):
  `0` ok · `1` generic/usage · `2` not found · `3` conflict · `4` environment
  (HOME unset / no agents) · `5` doctor found issues. Mapping lives in
  `cmd/equipr/exitcode.go` + `internal/errcode` sentinels (`ErrNotFound`,
  `ErrConflict`), wrapped at the point of error in the `install` package.
  **`doctor` now exits 5** when it finds issues (still prints issues, read-only).
- `[RESOLVED Phase 6]` **`--json` output** across `list`/`show`/`status`/`doctor`.
  `StatusEntry` and `DoctorIssue` gained json tags; `sourceSummary`/`pluginSummary`
  are the list/show/add payloads. `list`/`show` not-found errors map to exit 2.
- `[RESOLVED Phase 6]` **`--yes` / `-y`** is a global persistent flag. On install
  it installs into all detected agents (no multi-select) and all components
  (no prompt); on install+update it auto-resolves conflict prompts as
  **overwrite** — but only when `--on-conflict` was NOT explicitly set
  (`cmd.Flags().Changed`). An explicit `--on-conflict=fail`/`skip` still wins.
- `[RESOLVED Phase 6]` **Testing the CLI**: cmd tests drive the real cobra root
  (`newRootCmd().Execute()`) with a fake $HOME and overridden XDG vars (see the
  adrg/xdg gotcha). Every one of the 9 commands has at least one test.
- `[RESOLVED Phase 6]` Removed the unused `stubbed()` helper from `main.go`;
  root sets `SilenceErrors`/`SilenceUsage` so `main` prints once and can exit
  with the mapped code.

### Phase 7 — npm + archive sourcing

- `[RESOLVED Phase 7]` **`add` now accepts npm and archive origins** (the §8 fetch
  methods deferred since Phase 1). `model.OriginKind` (`git`/`npm`/`archive`) +
  `Source.Kind` (persisted; empty = legacy git). `source.DetectOrigin` classifies
  origins by heuristic (documented in README): explicit `npm:` prefix → npm;
  `.zip`/`.tar.gz`/`.tgz` URL → archive; `://`, `git@`, `.git` → git; an existing
  dir is git unless it has `package.json` and no `.git` (→ npm); a bare name is npm.
  `IDFromOrigin` strips `.zip`/`.tar.gz`/`.tgz` for clean IDs.
- `[RESOLVED Phase 7]` **npm fetch** shells out to `npm pack <spec> --json
  --pack-destination <tmp>`, parses `filename`, and extracts the tarball (a
  leading `npm:` is stripped). A local package dir (`package.json`, no `.git`) is
  classified npm and packed with `npm pack <dir>` — no network. Version comes from
  the manifest cascade (git SHA is "" for npm/archive).
- `[RESOLVED Phase 7]` **archive fetch** uses only stdlib (`net/http` +
  `archive/zip`/`archive/tar` + `compress/gzip`). Both extractors strip a single
  common top-level dir (npm's `package/` or a `pkg-1.0.0/` release wrapper) via a
  `stripPrefix` heuristic; tar.gz entries are buffered in memory first (fine —
  plugin archives are small).
- `[RESOLVED Phase 7]` **Failed re-fetch leaves the cache untouched**: npm/archive
  download to a temp first and only reset `dest` right before extraction, so a
  failed `update` re-fetch falls back to the existing content instead of wiping it.
- `[RESOLVED Phase 7]` `update`'s `refetchSource` keys on `src.Kind` first
  (npm/archive re-fetch from origin), then falls back to the git-based
  marketplace/plugin logic for `Kind == ""` (legacy sources).

### Phase 8 — polish, integrity & manual releases

- `[RESOLVED Phase 8]` **Releases are manual, not CI.** The old
  `.github/workflows/release.yml` was removed. `.goreleaser.yaml` mirrors
  `maquina-app/recuerd0-cli`: cross-platform binaries (darwin ad-hoc codesigned
  via `scripts/sign-darwin.sh` so they run on Apple Silicon), archives,
  `checksums.txt`, a Homebrew cask pushed to `maquina-app/homebrew-tap`, nfpm
  deb/rpm, and `install.sh` as a Release asset. `main.go` declares `commit`/`date`
  vars for the goreleaser `-X` ldflags.
- `[RESOLVED Phase 8]` **`--json` covers the mutating commands too**
  (`add`/`install`/`uninstall`/`remove` + the existing `list`/`show`/`status`/
  `doctor`/`update`). `add`'s "Fetching" progress line moved to stderr so stdout
  stays parseable. `sourceSummary` gained `kind`.
- `[RESOLVED Phase 8]` **Archive download sniffs magic bytes** (zip `PK\x03\x04`,
  gzip `\x1f\x8b`) before falling back to the URL extension, so a mislabeled
  `.zip`/`.tar.gz` still extracts.
- `[RESOLVED Phase 8]` **Source integrity is an equipr extension beyond §13**: a
  `Source.Digest` (sha256 over the fetched tree excluding `.git`, via
  `source.TreeDigest`) is recorded at add/update, and `doctor` gained a 4th case,
  `modified-cache`, flagging a registered source whose cache dir no longer
  matches. Sources added before digests existed (empty `Digest`) are skipped, so
  it's backward compatible.

## Spec detail (embedded source of truth)

- **Commands:** add, list, list <source-id>, show, install
  <source>/<plugin>[:<component>], update, remove, uninstall, doctor, status.
  Flags: `--mechanism`, `--on-conflict`, `--dry-run`, `--purge`, `--json`,
  `--yes`, `--agent`, `--component`.
- **XDG layout (§4):** `$XDG_STATE_HOME/equipr/equipr.lock`; `installs.json` +
  `sources.json` under the equipr state dir; `config.toml` under the config dir.
- **Data model (§5):** `Source`, `Plugin`, `Component`, `InstallRecord`.
- **Source types (§6):** marketplace vs Agent-Plugins (AP); origin kinds (§6.2/
  §8) git / npm / archive.
- **Version cascade (§7):** plugin.json → marketplace entry → git SHA → archive
  digest → `unknown`. Non-semver compare failures = "differ, can't rank", not an error.
- **Fetch (§8):** git clone/pull, npm pack, archive download.
- **§9.4:** commands normalize to `<name>/SKILL.md` everywhere.
- **§10.2:** COPY for claude-code/codex, SYMLINK for opencode/pi (individual-
  component symlinks only, never whole-dir). `--mechanism` is an explicit override.
- **§10.3:** local-modification conflict check via content hash comparison;
  `--on-conflict` flag across install+update.
- **§11:** update does 6 steps, auto re-applies to every recorded install
  (no separate apply step); lazy re-fetch for marketplace sources.
- **§13:** doctor flags broken symlink / vanished agent config dir / orphaned
  install record (after remove without `--purge`); plus equipr's `modified-cache`.
- **§14:** defined exit codes (0–5, documented in README + `equipr --help`).
- Whole-directory symlinks are unreliable for Claude Code and Codex skills;
  individual per-skill symlinks work everywhere. OpenCode & Pi dereference at any depth.
- OpenCode MCP uses `mcp` key with `type` (`"local"`/`"remote"`), `command` as an
  array — NOT Claude's `mcpServers`/string-inference shape.
- Codex TOML is the only target with no `sjson` equivalent → hand-rolled editor.
- Manifest path differs: AP = `plugin.json` at root; Claude Code = `.claude-plugin/plugin.json`.

## Commit cadence

Commit at each phase checkpoint (and meaningful sub-step). Commit messages
should reference the phase (e.g. `Phase 1: source add/list`). Keep the working
tree clean between phases.

---

## Status & verification

**Where we are:** Phases 0–8 are DONE (all committed; `go vet` / `go test -race`
green, gofmt clean). The brief's feature set and the polish pass are complete.

**Verify current state:**
```sh
go build ./... && go vet ./... && go test ./... -race -count=1
# release config + full pipeline dry-run:
goreleaser check && make release-snapshot
```

**End-to-end sanity check** (fake $HOME, real marketplace, or local AP git fixture):

```sh
# local AP git fixture (must be a git repo — `add` clones it)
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
./equipr status            # ok
./equipr doctor            # No issues found
./equipr remove fixture
./equipr doctor            # orphaned-record
./equipr uninstall fixture/demo
# re-add+reinstall, edit a target, then:
./equipr install ... --on-conflict=skip|overwrite|fail
```

Gotcha: `sandbox/` gets a read-only module cache under `sandbox/home` (go run).
Before reusing: `chmod -R u+w sandbox && rm -rf sandbox/home ...`. `sandbox/` is
gitignored — never `git add -A` blindly.
