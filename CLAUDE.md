# CLAUDE.md — equipr working notes for agents

> `AGENTS.md` is a **symlink** to this file — edit `CLAUDE.md` only. Read it at the
> start of every session. **Append** to the traps log, never rewrite: each entry is a
> bug that actually happened. `docs/` is gitignored local reference (`docs/DECISIONS.md`
> holds build history) — on disk, never committed.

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
6. **Treat fetched content as hostile.** Archives, npm tarballs, and marketplace
   manifests are attacker-controlled. Validate before writing to disk.

## Working environment

- Module `github.com/maquina-app/equipr`; `go.mod` declares **`go 1.24.0`**.
  CI uses `go-version: stable`.
- **Never test installs against the real `$HOME`.** Tests set `HOME`/`XDG_*` to
  a temp dir; manual checks use `./sandbox/{home,config,state,cache}`.
- e2e marketplaces: `coreyhaines31/marketingskills` (single plugin at `"./"`),
  `maquina-app/rails-claude-code` (10 plugins), `mattpocock/skills` (35 skills
  nested under `skills/<category>/`). Between them they cover every layout that
  has broken discovery so far.
- **equipr is documented outside this repo**, at
  <https://maquina.app/documentation/tools/equipr/> — source lives in the
  separate `maquina_site` repo (`src/documentation/tools/equipr/index.md`). It
  pins a version and quotes captured output, so any change to commands, flags,
  plain-text output, or JSON leaves it stale. Say so when you make one.

## Non-obvious stack choices (do not substitute without asking)

The agent reads `go.mod` for the dependency list. These are the choices whose
*reasoning* matters:

- **JSON edits go through `tidwall/sjson`/`gjson`, never unmarshal→marshal** —
  a round-trip reorders keys and reformats hand-edited files, violating
  constraint 2.
- **TOML writes are hand-rolled** (`internal/mcpmerge`) for the same reason: no
  Go TOML library preserves comments and ordering. Nothing in equipr *parses*
  TOML, so there is no TOML dependency at all.
- **git and npm shell out** via `os/exec` — that inherits the user's credential
  helpers, SSH agent, `.gitconfig` rewrites, and registry auth for free. No Go
  git library.
- **Archives use only the stdlib** (`net/http`, `archive/zip`, `archive/tar`).
- **Tests are stdlib-only.** There is no testify dependency.

## Repo layout

`internal/` mirrors the pipeline: `model` → `source` → `fetchr` → `version` →
`agent` (one file per target) → `install` → `state`/`config`, plus `mcpmerge`,
`ui`, `errcode`; `cmd/equipr/` is one file per command.

**`internal/mcpmerge` is the highest-risk package** — a bug there silently
corrupts a real user config. Write its tests first.

## Testing bar

- `internal/mcpmerge` **must** have golden-file tests per agent: before → apply
  edit → assert after matches byte-for-byte, unrelated content untouched.
- Real temp dirs over filesystem mocks.
- No network in unit tests. Local git fixtures, or gate behind a build tag.
- Every fixed bug gets a regression test that fails against the old code.
- **Test the composed thing, not the helper it calls.** A passing test of an
  options helper said nothing about whether the built `huh` field still
  rendered them checked. Render it instead: `m.Init(); m.View()` returns the
  prompt as a string, checkmarks included, with no TTY — the only way to
  observe huh's selection state from outside the package.

## Gotchas / traps log

- `[RESOLVED]` `sandbox/` must stay untracked — it holds cloned repos and the
  built binary. It's gitignored; never `git add -A` blindly without confirming.
- `[RESOLVED 2026-08]` The original spec files are consolidated into this file
  ("Spec detail" below); `docs/` is **gitignored** — on disk for reference, not
  committed. There is no `equipr-spec.md`; the build brief is the spec.
- `[RESOLVED Phase 4]` **§11's "six update steps" are not spelled out anywhere.**
  Reconstructed as: 1 lock → 2 load records+sources → 3 lazy re-fetch (only
  sources with records) → 4 reload metadata + §10.3 conflict check → 5 auto
  re-apply every recorded component (no separate apply step) → 6 persist, unless
  `--dry-run`. Flagged; not relitigated.
- `[RESOLVED Phase 4]` **`--dry-run` still re-fetches** (to report "would update
  v1→v2") but writes nothing and never prompts. `status` is fully read-only.
- `[RESOLVED Phase 4]` **Conflict detection is mechanism-aware.** Copy: compare
  hash(target) vs record.Hash. Symlink: the target *is* the source, so its
  content changes on every upstream update — a hash compare would false-positive
  every time. A symlink counts as modified only when the user detached it.
- `[RESOLVED Phase 4]` **`hashOf` must resolve symlinks before hashing.**
  `os.Lstat` reports a symlink as "not a dir", so a symlinked skill dir hashed as
  an empty file. Follow with `EvalSymlinks` and recurse.
- `[RESOLVED Phase 4]` **MCP records are not conflict-checked on update.** The
  merge only touches our key, so it is idempotent; a whole-file hash would
  false-positive on unrelated edits. `status` checks the config still contains
  the server name.
- `[RESOLVED Phase 4]` **Components removed upstream become `obsolete`**: update
  drops the record and reports it, leaving files for `uninstall`/`doctor`.
- `[RESOLVED Phase 6]` **Never `find /` or grep the whole disk.** Resolve the
  module cache once with `go env GOMODCACHE` and read only under it. A
  filesystem-wide scan costs minutes of I/O and floods the output.
- `[RESOLVED Phase 6]` **adrg/xdg caches base dirs at package `init()`.** Its
  exported `ConfigHome`/`StateHome`/`CacheHome` are populated from env at
  startup, so `t.Setenv` does **not** move them — override the exported vars
  directly and restore on cleanup. `$HOME` is read dynamically and is fine.
- `[RESOLVED audit 2026-08]` **Archive extraction must enforce path
  containment.** `filepath.Join(dest, entryName)` with a `../` entry writes
  outside the cache dir — proven exploitable via `equipr add <url>.zip`. All
  entries now go through `safeJoin`; tar symlink/hardlink/device entries are
  skipped rather than recreated. Regression: `internal/fetchr/traversal_test.go`.
- `[RESOLVED audit 2026-08]` **cobra's `cmd.Print`/`Printf`/`Println` write to
  STDERR**, not stdout — it intends them for usage text. Using them for results
  made `equipr list > file` produce an empty file. Command results go through
  `outf()` (stdout); only progress and diagnostics use `PrintErrf`.
- `[RESOLVED audit 2026-08]` **`update` must persist the refreshed source digest
  even when no version changed.** The save was gated on a plugin name/version
  diff, so a content-only upstream edit (the normal case for a skill) left a
  stale digest and `doctor` reported `modified-cache` forever — with no command
  able to clear it. `refreshedSourcesChanged` now compares `Digest` too.
- `[RESOLVED audit 2026-08]` **`install.Result.Records` is this run's placements
  only.** It used to return the whole manifest, so installing one component
  reported every previously-installed component as freshly installed.
- `[RESOLVED audit 2026-08]` **Directory hashes mix in relative paths**
  (scheme-tagged `t1:`); content-only concatenation made renames, moves, and
  added empty files invisible to the §10.3 check. A *single file* still hashes
  content alone, because a command is installed under a different name than its
  source (`commands/x.md` → `x/SKILL.md`) and must compare equal. Bare-hex
  records from older versions are still honored via `hashMatches`, so upgrading
  does not mark every target modified.
- `[RESOLVED audit 2026-08]` **TOML table keys need quoting; JSON paths were
  already escaped.** An MCP server named reverse-DNS style wrote
  `[mcp_servers.io.github.acme]`, which TOML reads as nested tables, not one
  server. Use `mcpmerge.TomlKey`. Header matching compares *parsed key segments*
  so a hand-written `[mcp_servers."demo"]` is updated rather than duplicated —
  two tables with the same key is invalid TOML.
- `[RESOLVED audit 2026-08]` **Agent config writes are atomic** (temp + rename,
  preserving mode; 0600 for new files). These files hold credentials, and a
  truncated `~/.claude.json` breaks the user's agent.
- `[RESOLVED audit 2026-08]` **A marketplace entry equipr cannot fetch is
  skipped, not fatal.** `source` was typed `string`, so one object-form entry
  (`github`/`npm`/`archive`) failed the whole document and took every usable
  sibling plugin with it. It is now `json.RawMessage`; unresolvable entries land
  in `Source.UnsupportedPlugins` and are reported.
- `[RESOLVED audit 2026-08]` **`add` takes the state lock.** It wrote
  `sources.json` unlocked while `update`/`remove` mutate it under the lock.
- `[RESOLVED subpath]` **A `#subpath` fragment is not part of a clone URL.**
  `refetchSource` passed `src.Origin` verbatim to `GitClone`/`NpmPack`/
  `ArchiveDownload`, so an `update` of a subpath source would fetch
  `https://…/repo#plugins/foo` — invalid. Everything that fetches goes through
  `originOf(src).Base`; everything that *identifies* keeps the raw origin.
  `DetectOrigin` is likewise classified from the base, or `pkg.zip#sub` loses
  its archive suffix and falls through to git.
- `[RESOLVED subpath]` **`/tree/<ref>/<path>` cannot be split by counting
  segments** — a branch may contain slashes (`feature/x`). The tail stays
  unresolved in `Origin.TreeRest` until after the fetch, then splits at the
  first candidate that is a real ref in the clone. Since equipr clones the
  default branch shallowly, a ref that resolves *is* the fetched branch; any
  other is reported with the `#` form as the way forward, never silently
  resolved against the default branch's tree. The form is http(s)-only: on a
  local path, a directory named `tree` is a directory.
- `[RESOLVED 2026-08]` **Both `huh` multi-selects defaulted to nothing
  selected.** huh toggles with space and submits with enter, so `equipr install
  <src>/<plugin>` followed by enter picked no components and installed nothing —
  and the failure message claimed *the plugin* had no installable components.
  Options are now pre-checked (`ui.allSelected`) with a "space toggles, enter
  confirms" hint, the empty-plugin check moved ahead of every prompt, and
  "nothing selected" has its own message.
- `[RESOLVED 2026-08]` **`Source.AddedAt` was never stamped** — nothing in
  non-test code set it, so every entry in `sources.json` serialized as
  `0001-01-01T00:00:00Z`. `add` stamps it; `upsertSource` (re-add) and
  `applyFresh` (update) carry the original forward instead of resetting it,
  backfilling legacy zero values.
- `[RESOLVED 2026-08]` **Agent detection is config dir OR binary on `$PATH`**
  (`agent.Presences`/`Present`); the prompt labels each option with which
  signal fired. Consequence for tests: detection is no longer a pure function
  of the fake `$HOME` — a host with `claude`/`opencode`/`pi` installed makes a
  "no agents" `$HOME` detect three of them. Any test asserting absence must
  point `$PATH` at an empty dir (`fakeEnvWithAgents(t, false)`,
  `agent.emptyPath`), and must therefore not shell out to git/npm.
- `[RESOLVED 2026-08]` **A marketplace entry with `"source": "./"` was
  reported unfetchable.** `normalizeSubdir` returned `""` for both "the source
  root" and "this path escapes the tree", and `parseMarketplace` treated any
  empty subdir as unresolvable — so a single-plugin marketplace that roots its
  entry at the repo (`coreyhaines31/marketingskills`) loaded 0 plugins and
  skipped its only one. `normalizeSubdir` now returns `(sub, ok)`: root is
  `("", true)`, an escape is `("", false)`. `origin.go` keeps rejecting a `#`
  fragment that resolves to root — a fragment must name a subdirectory.
- `[RESOLVED 2026-08]` **`skills/` and `commands/` are walked recursively.**
  The scan was one level deep, so a repo that groups components by category
  (`skills/engineering/tdd/SKILL.md` — mattpocock/skills does this for all 35)
  resolved its plugin with zero installable components. A component is named by
  its leaf directory/file, not its path: that is the name its author documents
  and every agent displays. Descent stops at a directory holding `SKILL.md`, so
  a skill's own bundled files are not mistaken for skills. Because leaf names
  are not unique across a tree and skills+commands share one flat install
  namespace (§9.4), a duplicate name is a hard error from `Load` — the
  alternative is one component silently overwriting another in the user's
  agent. Note this aborts the whole source, unlike an unfetchable marketplace
  entry, which is skipped.
- `[RESOLVED 2026-08]` **Tables go through `text/tabwriter`, never `%-Ns`.**
  `list` and `status` both padded to guessed widths, so any value wider than
  its slot shoved every column right of it out of alignment — and real plugin
  names are routinely wider than the guess.
- `[RESOLVED 2026-08]` **`DetectOrigin` sends any existing path it does not
  recognise to git** (`os.Stat` succeeding is the whole test), so an ordinary
  directory — or a plain *file* — used to fail with a raw
  `git clone: repository does not exist`. `source.CheckLocalOrigin` now names
  the real problem before anything is fetched. Remote origins are untouched:
  the check returns nil for anything containing `://` or starting `git@`.
- `[RESOLVED 2026-08]` **Only agents on `$PATH` are pre-checked** in the install
  picker; a config-only agent is listed but unchecked, because a config dir
  outlives an uninstalled agent. Guard that must not be removed: when *nothing*
  is on `$PATH`, pre-check everything — a picker with no checked rows makes
  enter a silent no-op, which is the bug pre-checking exists to prevent.
- `[RESOLVED 2026-08]` **Garbled terminal output is the terminal, not equipr.**
  Output drifting right until it wraps, so two rows share a line, is `ONLCR`
  left off — a `\n` that moves down without returning to column 0, typically
  after an interrupted `huh` prompt. Confirm by redirecting to a file
  (`equipr list -c > /tmp/out.txt`); if the file is clean, `stty sane` fixes
  the terminal. Cost real time chasing it as a `tabwriter` bug once.
- `[DECIDED 2026-08]` **`npm pack` runs `prepack`/`prepare`/`postpack`, and
  that is intentional — do not add `--ignore-scripts`.** Verified: those three
  run when packing a local dir (a `package.json` dir with no `.git` classifies
  as npm), while `preinstall`/`install`/`postinstall` never run because nothing
  is installed. It looks like a supply-chain hole and reads like an easy
  hardening win; Mario's call is that some skills legitimately need install
  scripts and that is not equipr's concern. Reversing this needs his say-so,
  not a security argument.
- `[OPEN]` **MCP manifests are read from `mcp.json` only.** Claude Code plugins
  may declare servers in `.mcp.json` or inline in `plugin.json`; those show no
  MCP components. Documented in the README's Known limitations.
- `[RESOLVED 0.5.0]` **`info/exclude` is shared by every linked worktree.**
  `git rev-parse --git-path info/exclude` in a linked worktree returns the
  *main* repository's `.git/info/exclude` — git keeps `info/` in the common
  dir, and there is no per-worktree exclude. The 0.5.0 brief assumed one. So
  each project root owns a block keyed by its absolute path, the
  read-modify-write is flock'd next to the file, and blocks whose root no
  longer exists are pruned on every sync (that is the cleanup for a deleted
  worktree). Side effect, documented: a root's patterns apply in sibling
  worktrees too.
- `[RESOLVED 0.5.0]` **Installing one component dropped its siblings' records.**
  `install.Run` rebuilt the manifest as "everything not from this
  source/plugin" + this run's placements, so `install src/p:a` after a full
  install forgot `b` while its files stayed on disk. Records of the plugin that
  a run neither plans nor skips are now carried over.
- `[RESOLVED 0.5.0]` **Records point into a cache entry that a pin can move.**
  `InstallRecord.SourcePath` is absolute into `sources/<id>` or
  `sources/<id>@<sha12>`; when a branch pin moves, update must re-anchor it
  (`rebaseSourcePath`) before hashing or re-applying, or it re-applies the old
  commit forever. A no-op for unpinned sources.
- `[RESOLVED 0.5.0]` **"unchanged" must also mean the target was not edited.**
  Comparing the prior record's source hash to the new one called an overwrite
  of a locally modified target "unchanged". The outcome now checks the
  conflict result first.
- `[DECIDED 0.5.0]` **0.4.0 bytes are guarded by goldens**
  (`cmd/equipr/golden_test.go`, `-update-golden`). New fields that would
  appear in user-scope files (`ref`, `resolved_sha`, `moved`) are `omitempty`
  and set only for pinned sources. The one deliberate break is
  `install --json`, which now emits the audit schema at both scopes.
- `[DECIDED 0.5.0]` **Lock order: manifest lock → cache lock; never wait on the
  global lock while holding a cache lock.** A project update holds only its
  root's lock and takes the global lock just for the `sources.json` write,
  after releasing cache locks — otherwise it can deadlock against a user
  update (global → cache). Cache locks time out at 60 s (exit 4).
- `[DECIDED 0.5.0]` **Project uninstall deletes `.mcp.json` only when it is
  provably empty** (`{}` or an empty `mcpServers`) and untracked. It is the one
  place equipr removes a config file; anything else in it keeps it.
- `[CORRECTED 2026-12]` **`update`'s `obsolete` branch keeps the record, it
  does not drop it.** The Phase-4 note above ("drops the record … leaving files
  for `uninstall`/`doctor`") was self-contradictory: `uninstall` is
  manifest-driven, so a dropped record made the installed files unreachable by
  any command, and the source stays registered so `doctor`'s orphaned-record
  check never fires. Each later update re-flags it until the user uninstalls.
- `[RESOLVED 2026-12]` **A failed `add` may only clean up a cache dir it
  created.** The cleanup ran on every `Load` failure, including a re-add of a
  *registered* origin — the refresh path — so an upstream that broke its
  manifest deleted the cache that symlinked (opencode/pi) installs point into.
  Cleanup is gated on the ID not being registered before the add.
- `[RESOLVED 2026-12]` **A subprocess deadline needs `cmd.WaitDelay`.**
  `exec.CommandContext` kills git, not its children (`git-remote-https`, ssh,
  hooks), and `CombinedOutput`/`Output` wait for every holder of the pipe — so
  the deadline fired and equipr still blocked, holding the lock. A test using
  `Run()` with no pipes cannot see this; test through `CombinedOutput`.
- `[RESOLVED 2026-12]` **MCP presence is a key lookup, never a text search.**
  `~/.claude.json` holds per-project `mcpServers` maps, URLs, and paths, so a
  server's name survives in the file after its key is gone. `status` and
  `doctor` go through `agent.HasMCP` (gjson / parsed TOML header), the same key
  the editors write.
- `[OPEN 2026-12]` **`make release-check` fails on `homebrew_casks.hooks.post.install`
  — do not "fix" it by renaming the key.** goreleaser 2.20 deprecates it, and
  `goreleaser check` treats any deprecation as failure. The schema's sibling
  `install_steps` renders `postflight_steps do`, Homebrew 7's *declarative*
  steps DSL: our Ruby body (`system_command`, `#{staged_path}`) then fails to
  load (`undefined local variable 'staged_path'`), breaking `brew install
  equipr` for everyone. The legacy `postflight` still loads with a deprecation
  warning, so releases ship with it. Migrating means rewriting the body as
  steps (`on_macos { run "/usr/bin/xattr", … }`) and proving it with a real
  `brew install` from the tap. Check a generated cask loads with
  `brew ruby -e "require 'cask/cask_loader'; Cask::CaskLoader::FromContentLoader.new(File.read('dist/homebrew/Casks/equipr.rb')).load(config: nil)"`.

## Spec detail (embedded source of truth)

- **Commands:** add, list, list <source-id>, show, install
  <source>/<plugin>[:<component>], update, remove, uninstall, doctor, status.
  Flags: `--mechanism`, `--on-conflict`, `--dry-run`, `--purge`, `--json`,
  `--yes`, `--agent`, `--component`.
- **XDG layout (§4):** `$XDG_STATE_HOME/equipr/` holds `equipr.lock`,
  `installs.json`, `sources.json`; `config.toml` under the config dir (reserved,
  nothing reads it yet).
- **Data model (§5):** `Source`, `Plugin`, `Component`, `InstallRecord`.
- **Source types (§6):** marketplace vs Agent-Plugins (AP); origin kinds (§6.2/
  §8) git / npm / archive.
- **Subpath origins (equipr extension):** `<origin>#<subdir>` and forge
  `/tree/<ref>/<path>` URLs address one plugin inside a multi-package repo.
  `source.ParseOrigin` splits into `Base` (fetched) + `Subpath` (selected),
  recorded as `Source.Subpath` and folded into `Plugin.SourceDir` so install
  resolves `LocalDir/SourceDir/Path` unchanged. Addressing only — the AP spec
  roots a plugin at a directory and leaves discovery to clients, so nothing is
  required of the repo.
- **Version cascade (§7):** plugin.json → marketplace entry → git SHA → archive
  digest → `unknown`. Non-semver compare failures = "differ, can't rank", not an
  error (`version.Compare` returns `Incomparable`).
- **Fetch (§8):** git clone/pull, `npm pack`, archive download (512 MiB cap).
- **§9.4:** commands normalize to `<name>/SKILL.md` everywhere.
- **§10.2:** COPY for claude-code/codex, SYMLINK for opencode/pi — see constraint 5.
- **§10.3:** local-modification check via content hash; `--on-conflict` across
  install + update.
- **§11:** update does 6 steps, auto re-applies to every recorded install.
- **§13:** doctor flags broken-symlink / vanished-config-dir / orphaned-record,
  plus equipr's `modified-cache`.
- **Scope (0.5.0):** `--scope user|project` + `--root` on install, uninstall,
  update, status, doctor. Project: `<root>/.claude/skills`, `<root>/.mcp.json`
  (claude-code only — other agents have no verified layout, exit 4 or skipped
  under `--on-conflict skip`), always copy, records + lock in
  `<root>/.equipr/` with root-relative targets, never touches `$HOME` or the
  XDG state. Exclusion via `info/exclude` blocks; a tracked `.mcp.json` is
  refused unless `--allow-tracked`.
- **Pinning (0.5.0):** `add --ref` (git only; no `@` syntax). `Source.Ref` +
  `ResolvedSHA`; pinned trees cached at `sources/<id>@<sha12>` (immutable,
  kept until `remove --purge`); `update` re-resolves with `ls-remote`.
- **§14 exit codes** (equipr's documented choice, also in README + `--help`):
  `0` ok · `1` generic/usage · `2` not found · `3` conflict · `4` environment ·
  `5` doctor found issues.
- Whole-directory symlinks are unreliable for Claude Code and Codex skills;
  individual per-skill symlinks work everywhere. OpenCode and Pi dereference at
  any depth.
- OpenCode MCP uses the `mcp` key with an explicit `type` (`local`/`remote`) and
  `command` as an **array** — not Claude's `mcpServers` string-inference shape.
- Manifest path differs: AP = `plugin.json` at root; Claude Code =
  `.claude-plugin/plugin.json`. MCP filename differs too: AP `mcp.json` vs
  Claude Code `.mcp.json`.

## Release procedure (manual — no release CI)

Cut **manually from a Mac** with GoReleaser: macOS binaries are ad-hoc
codesigned (`scripts/sign-darwin.sh`) so they run on Apple Silicon. Produces
archives (darwin/linux/windows × amd64/arm64), `checksums.txt`, `install.sh`,
`.deb`/`.rpm`, and a Homebrew **cask** pushed to `maquina-app/homebrew-tap`.
One-time: `brew install goreleaser && gh auth login`.

```sh
# validate
make test && go fmt ./... && make release-check && make release-snapshot

# 1. write the release notes first — docs/releases/vX.Y.Z.md (local only:
#    docs/ is gitignored, so they are never committed, just read in step 4)
# 2. tag (the version is stamped from it)
git tag vX.Y.Z && git push origin vX.Y.Z
# 3. build + publish
HOMEBREW_TAP_TOKEN=$(gh auth token) GITHUB_TOKEN=$(gh auth token) goreleaser release --clean
# 4. REQUIRED — changelog generation is off, so the body ships empty without this
gh release edit vX.Y.Z --notes-file docs/releases/vX.Y.Z.md
# 5. verify assets present, not a draft, body populated
gh release view vX.Y.Z
```

A `gh` token with `repo` scope covers both repos (`contents:write` on `equipr`
to publish, on `homebrew-tap` to push the cask).

## Working rhythm

- Commit at each meaningful checkpoint; keep the tree clean between them. No AI
  attribution in commit messages.
- Verify with: `go build ./... && go vet ./... && go test ./... -race -count=1`,
  plus `gofmt -l .` (excluding `sandbox/`).
- For an end-to-end check, build a local AP git fixture (it must be a git repo —
  `add` clones it), point `HOME`/`XDG_*` at `sandbox/`, then walk
  add → install → status → doctor → remove → doctor → uninstall, and exercise
  `--on-conflict=skip|overwrite|fail` against a hand-edited target.
  `sandbox/home` picks up a read-only module cache; `chmod -R u+w sandbox`
  before deleting.
