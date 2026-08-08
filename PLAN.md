# PLAN — equipr implementation status tracker

Plan manager. Authoritative status of what is implemented. Update this file at
every commit/phase checkpoint. Detailed tasks live in `docs/IMPLEMENTATION_PLAN.md`;
constraints & gotchas in `AGENTS.md`.

Legend: ⬜ not started · 🟡 in progress · ✅ done

---

## BLOCKERS

| # | Status | Issue |
|---|--------|-------|
| B1 | ✅ | `equipr-spec.md` does not exist — user confirmed the **build brief is the spec**. Proceeding from `docs/equipr-build-brief.md`. |
| B2 | ✅ | Command list for Phase 0 stub settled (see AGENTS.md "Spec detail recovered"). |

---

## Phase 0 — Scaffold
| Task | Status |
|------|--------|
| git init, .github workflows in place | ✅ |
| docs renamed to brief filenames | ✅ |
| AGENTS.md, IMPLEMENTATION_PLAN.md, PLAN.md | ✅ |
| go.mod + deps | 🟡 |
| cmd/equipr/main.go cobra root + stubbed subcommands | 🟡 |
| README, .gitignore | 🟡 |
| build/vet/test pass | 🟡 |
| **Phase 0 DoD** | 🟡 |

## Phase 1 — Data model + source add/list
| Task | Status |
|------|--------|
| model types | ✅ |
| source type detection + parsing | ✅ |
| fetchr git | ✅ |
| version cascade | ✅ |
| config XDG + sources.json | ✅ |
| add/list/list<id>/show | ✅ |
| **Phase 1 DoD** | ✅ |

## Phase 2 — Agent detection + skill/command install
| Task | Status |
|------|--------|
| agent detection + path/format | ✅ |
| skill install (copy/symlink policy) | ✅ |
| command → SKILL.md normalization | ✅ |
| ui multi-select | ✅ |
| state installs.json + flock | ✅ |
| install <source>/<plugin>[:<component>] | ✅ |
| **Phase 2 DoD** | ✅ |

## Phase 3 — MCP server install
| Task | Status |
|------|--------|
| mcpmerge JSON editor | ✅ |
| mcpmerge TOML editor | ✅ |
| golden-file tests per agent | ✅ |
| wire MCP into install | ✅ |
| **Phase 3 DoD** | ✅ |

## Phase 4 — Update propagation
| Task | Status |
|------|--------|
| update six steps | ✅ |
| lazy re-fetch | ✅ |
| conflict hash check | ✅ |
| auto re-apply | ✅ |
| dry-run / status | ✅ |
| **Phase 4 DoD** | ✅ |

## Phase 5 — Remove/uninstall/doctor + conflicts
| Task | Status |
|------|--------|
| remove / uninstall | ✅ |
| doctor | ✅ |
| --on-conflict behavior | ✅ |
| --purge | ✅ |
| **Phase 5 DoD** | ✅ |

## Phase 6 — Scripting/polish
| Task | Status |
|------|--------|
| --json output (list/show/status/doctor) | ✅ |
| exit codes (§14, documented) | ✅ |
| --yes | ✅ |
| README usage | ✅ |
| --help reconciliation | ✅ |
| every command tested | ✅ |
| **Phase 6 DoD** | ✅ |

## Phase 7 — npm + archive sourcing (spec §8 remainder)
| Task | Status |
|------|--------|
| origin-kind detection (git/npm/archive) | ✅ |
| fetchr NpmPack (shell out to npm pack) | ✅ |
| fetchr ArchiveDownload (zip/tar.gz, stdlib) | ✅ |
| wrapper-dir stripping (package/ etc.) | ✅ |
| wire into add + update lazy re-fetch | ✅ |
| hermetic tests (no network) | ✅ |
| **Phase 7 DoD** | ✅ |

## Phase 8 — polish, integrity & manual releases (nice-to-haves)
| Task | Status |
|------|--------|
| goreleaser + Homebrew cask (mirrors recuerd0-cli) | ✅ |
| manual release procedure (docs/RELEASING.md; no release CI) | ✅ |
| update --json | ✅ |
| --json for add/install/uninstall/remove | ✅ |
| shell completions docs | ✅ |
| archive magic-byte sniffing (mislabeled ext) | ✅ |
| source integrity digest + doctor modified-cache | ✅ |
| tests: marketplace archive, update archive, TreeDigest, magic sniff, --json | ✅ |
| examples/ + README polish | ✅ |
| **Phase 8 DoD** | ✅ |

---

## Session log

- **Session 1**: Read build brief + the two provided docs. Created git repo,
  scaffold dirs, moved workflows, renamed docs, wrote AGENTS.md + implementation
  plan + this plan manager. Identified blocker B1 (missing equipr-spec.md).
- **Session 2**: User confirmed the **build brief is the spec** (no
  equipr-spec.md). Resolved B1/B2. Implemented **Phase 1**: model, source
  (marketplace + AP detect/parse), fetchr git, version cascade, config
  (XDG + sources.json), add/list/show. Verified `add` end-to-end against
  `maquina-app/rails-claude-code` (marketplace, 10 plugins) and a local AP
  fixture. Hermetic tests for version/source/config/fetchr. All green with -race.
- **Session 2**: Implemented **Phase 2**: agent package (4 agents, detection,
  copy/symlink §10.2), skill/command install with §9.4 SKILL.md normalization,
  state (installs.json + flock), ui multi-select, install orchestration with
  content-hash records. Verified end-to-end into fake $HOME for all 4 agents.
  Tests green with -race. **Checkpoint reached before Phase 3 (MCP merge).**
- **Session 3**: Implemented **Phase 3**: `internal/mcpmerge` (sjson JSON editor
  preserving every unrelated byte; hand-rolled TOML table editor preserving
  comments/spacing/CRLF), `agent.InstallMCP` with per-agent config path + shape
  (claude/pi `mcpServers`, opencode `mcp` with array command + type,
  codex `[mcp_servers.*]`), wired MCP components into `install.Run` and the
  `install:component` CLI resolution. Added `MechanismConfig`. Golden-file tests
  per agent (byte-for-byte before→after) in both `mcpmerge` and `agent`;
  install integration test. Verified end-to-end against a local AP fixture with
  `mcp.json` into all 4 agents (pre-existing content preserved, JSON valid,
  records written). All green with -race.
  - **Decision (flagged):** sjson appends a new JSON object key with compact
    formatting (`  ,"search":{...}`), which is valid JSON and preserves all
    unrelated bytes — matches the brief's requirement; the touched region is
    not reformatted. TOML replace preserves the blank line separating a table
    from the next header.
- **Session 4**: Implemented **Phase 4** (update propagation): `install.Update`
  (six §11 steps: lock → load → lazy re-fetch sources that have records →
  reload metadata + §10.3 conflict check → auto re-apply every recorded
  component → persist, unless `--dry-run`), `install.Status` (read-only
  ok/modified/missing per record), CLI `equipr update` (`--dry-run`,
  `--on-conflict=prompt|overwrite|skip|fail`) + `equipr status`, and
  `ui.ConfirmOverwrite` prompt. Fixed `hashOf` to resolve symlinks before
  hashing (symlinked skill dirs were hashing as empty files). Made conflict
  detection mechanism-aware (copy = hash compare; symlink = target detached
  from source). Tests: version-bump re-apply everywhere, conflict prompt
  accept/decline, `--on-conflict=fail`, dry-run mutates nothing, status states.
  Verified end-to-end against a local AP git fixture (add → install into
  claude+pi → bump → dry-run → update → status → conflict policies). All green
  with -race.
- **Session 5**: Implemented **Phase 5** (remove/uninstall/doctor + conflicts):
  `install.RemoveSource` (source registry + `--purge`: drops records, removes
  installed targets incl. MCP config keys, deletes cache clone), `install.Uninstall`
  (plugin/component, works on orphaned records, operates purely from installs.json),
  `install.Doctor` (three §13 cases: orphaned-record after remove-without-purge,
  vanished-config-dir, broken-symlink). Added `mcpmerge.DeleteJSON` (sjson) +
  hand-rolled `DeleteTOMLTable`, and `agent.RemoveMCP` to reverse an MCP merge
  surgically. Threaded `--on-conflict` into `install.Run` via a shared
  `resolvePolicy` (previously install always overwrote), added `agent.TargetPath`
  for pre-install conflict detection, and made a skipped install conflict keep
  the prior record (mirrors update). CLI: real `remove`/`uninstall`/`doctor`
  commands + `install --on-conflict`. Tests: doctor three cases, remove/uninstall/
  purge, mcpmerge delete golden files, agent RemoveMCP golden, install conflict
  policy. Verified end-to-end (doctor clean/orphaned/vanished/broken, purge, and
  all four install conflict modes). All green with -race.
- **Session 6**: Implemented **Phase 6** (scripting/polish): `--json` on
  `list`/`show`/`status`/`doctor` (bonus), global `--yes`/`-y` (all detected
  agents, all components, conflict prompts auto-resolve as overwrite unless
  `--on-conflict` is explicit), and documented exit codes (§14: 0 ok, 1 error/
  usage, 2 not found, 3 conflict, 4 environment, 5 doctor-issues). Added
  `internal/errcode` sentinels (`ErrNotFound`/`ErrConflict`) wrapped in
  `install` package + `cmd/equipr/exitcode.go` mapping; `doctor` now exits 5 when
  it finds issues. Removed the unused `stubbed()` helper. Wrote a real README with
  usage examples and exit-code table. Added the first `cmd/equipr` tests: every
  command (add/list/show/install/update/remove/uninstall/doctor/status) exercised
  via the real cobra root with a fake $HOME + overridden XDG vars (adrg/xdg
  caches base dirs at init, so cmd tests override the exported vars directly),
  plus a DoD check that all 9 commands exist with help text and exit-code mapping
  tests. Verified end-to-end (`--json` shapes, exit 2/3/4/5, `--yes` overwrite).
  All green with -race.
- **Session 7**: Implemented **Phase 7** (npm + archive sourcing, the §8
  remainder deferred since Phase 1). Added `model.OriginKind` (`git`/`npm`/`archive`)
  + `Source.Kind`, `source.DetectOrigin` (§6.2 origin classification: explicit
  `npm:` prefix, archive by URL extension, git by URL/git@/.git or existing repo/AP
  dir, local `package.json`-only dirs pack via npm, bare names are npm),
  `fetchr.NpmPack` (shell out to `npm pack --json`, extract tarball) +
  `fetchr.ArchiveDownload` (stdlib `net/http` + `archive/zip`/`archive/tar`/`gzip`)
  + `fetchr.Fetch` dispatch, wrapper-dir stripping (single common top dir like
  npm's `package/` or a `pkg-1.0.0/` release wrapper). Wired into `add` (via
  `DetectOrigin` + `Fetch`) and `update`'s lazy re-fetch (`refetchSource` keys on
  `Kind`). `IDFromOrigin` now strips `.zip`/`.tar.gz`/`.tgz` for clean IDs.
  Failure leaves dest untouched so a failed re-fetch falls back to existing
  content. Tests: origin detection, archive download (httptest, no network),
  npm pack (local dir pack; skipped if npm absent), cmd `add` for archive + npm,
  IDFromOrigin extensions. Verified e2e: add+install from a local npm package
  dir and a served zip. All green with -race.
- **Session 8**: Implemented **Phase 8** (polish/integrity/manual releases).
  Mirroring `maquina-app/recuerd0-cli`, rewrote `.goreleaser.yaml` (cross-platform
  binaries + ad-hoc darwin codesign, archives, checksums.txt, Homebrew cask to
  `maquina-app/homebrew-tap`, nfpm deb/rpm, `install.sh` Release asset) and added
  `scripts/sign-darwin.sh` + `scripts/install.sh` + a `Makefile` (build/test/
  release-check/release-snapshot). Removed `.github/workflows/release.yml` —
  releases are cut manually from a Mac; documented the full procedure in
  `docs/RELEASING.md` (+ README + AGENTS.md). Added `update --json` and `--json`
  to `add`/`install`/`uninstall`/`remove` (progress messages moved to stderr so
  stdout stays parseable). Archive download now sniffs magic bytes so a
  mislabeled `.zip`/`.tar.gz` still extracts. Added source integrity: `Source.Digest`
  (sha256 over the fetched tree, excluding `.git`), recorded at add/update, and a
  new doctor case `modified-cache`. Added `sourceSummary.Kind`, an `examples/`
  folder, and shell-completion docs. Tests: `--json` scripting flow, marketplace
  archive add, update archive source, TreeDigest, magic-sniff, doctor
  modified-cache. Validated the full goreleaser snapshot pipeline. All green.
