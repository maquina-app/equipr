# HANDOFF — start a new session at Phase 6

This file is the entry point for a brand-new session resuming `equipr`.
Read it first, then `AGENTS.md` (constraints, gotchas, HANDOFF section) and
`PLAN.md` (status tracker) and `docs/IMPLEMENTATION_PLAN.md` (task breakdown).

> ⚠️ **First, always load the repo's `AGENTS.md`** — it's the living log of
> decisions, gotchas, and traps. This file is a shortcut to the essentials; it
> does not replace AGENTS.md.

---

## Where we are

**Phases 0–8 are DONE and committed** (working tree clean, `go vet` /
`go test ./... -race` green, gofmt clean):

- **Phase 0** scaffold · **Phase 1** model/source/fetchr/version/config + add/list/show
- **Phase 2** agent detection + skill/command install (§10.2 copy/symlink, §9.4 SKILL.md)
- **Phase 3** MCP server install (`internal/mcpmerge` surgical JSON/TOML + `agent.InstallMCP`)
- **Phase 4** update propagation (`install.Update` six §11 steps, `--dry-run`, `equipr status`)
- **Phase 5** remove/uninstall/doctor + conflicts — `install.RemoveSource` (with
  `--purge`), `install.Uninstall`, `install.Doctor` (three §13 cases),
  `agent.RemoveMCP` + `mcpmerge.DeleteJSON`/`DeleteTOMLTable`, and `--on-conflict`
  threaded through `install.Run` (shared `resolvePolicy`).
- **Phase 6** scripting/polish — `--json` on list/show/status/doctor; documented
  exit codes (§14) via `internal/errcode` sentinels + `cmd/equipr/exitcode.go`;
  global `--yes`/`-y`; real README; `--help` reconciliation; first `cmd/equipr`
  tests covering all 9 commands; removed the unused `stubbed()` helper.
- **Phase 7** npm + archive sourcing — the §8 fetch set (git, npm pack, archive
  download) is complete. See AGENTS.md Phase 7 decisions.
- **Phase 8** polish/integrity/manual releases — manual goreleaser + Homebrew
  cask (mirrors recuerd0-cli), `docs/RELEASING.md` procedure, `--json` on the
  mutating commands + `update --json`, archive magic-byte sniffing, source
  integrity digests + `doctor modified-cache`, `examples/`, shell-completion docs.
  See AGENTS.md Phase 8 decisions.

**Next: none — the brief's feature set is complete and the polish pass is done.**

---

## How to verify the current state (do this first)

```bash
cd /Users/mariochavez/Development/maquina/equipr
go build ./... && go vet ./... && go test ./... -race -count=1
```

End-to-end sanity check with a local AP **git** fixture (fake `$HOME` in
`sandbox/` — `add` clones the fixture, so it MUST be a git repo first):

```bash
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
./equipr status                     # both ok (copy + symlink)
./equipr doctor                     # No issues found
./equipr remove fixture
./equipr doctor                     # 2 orphaned-record
./equipr uninstall fixture/demo     # still works on orphaned records
./equipr remove fixture --purge     # (if re-added) drops records + files + cache
# re-add + reinstall, edit a target, then:
./equipr install fixture/demo:demo -a claude-code --on-conflict=skip|overwrite|fail
```

Gotcha: `sandbox/` gets a read-only module cache under `sandbox/home` (go run).
Before reusing that path: `chmod -R u+w sandbox && rm -rf sandbox/home ...`.
`sandbox/` is gitignored — never `git add -A` blindly.

---

## Phase 6 — task list (from docs/IMPLEMENTATION_PLAN.md)

- [x] `--json` output across `list`/`show`/`status` (plus `doctor`).
- [x] Exit codes per §14 (numbers picked: 0/1/2/3/4/5 — documented in README + `--help`).
- [x] `--yes` behavior (skip confirmations).
- [x] README with real usage examples.
- [x] Reconcile `equipr --help` against the full command reference in spec §13.
- [x] Ensure every command in the spec reference exists, is documented in `--help`,
      and has at least one test.

**Phase 6 DoD: DONE** — every command in the spec's command reference exists, is
documented in `--help`, and has at least one test.

### Notes / hooks already in place

- All ten commands are registered in `cmd/equipr/main.go` (add, list, show,
  install, update, remove, uninstall, doctor, status). `equipr --help` is
  close to complete.
- `list`/`show`/`status` currently render text tables only. `status` already
  computes `StatusEntry` (ok/modified/missing per record) — a natural `--json`
  payload.
- `--on-conflict` and `--dry-run` exist on update; `--on-conflict`, `--agent`,
  `--component`, `--mechanism` on install; `--purge` on remove. `--yes` is not
  implemented anywhere yet.
- `stubbed()` in `main.go` is now unused (all commands are real) — remove it.

---

## Key decisions made so far (do NOT relitigate unless the user asks)

- **The build brief (`docs/equipr-build-brief.md`) IS the authoritative spec** —
  there is no `equipr-spec.md` and none will be provided.
- Agent detection = config-dir existence under `$HOME`.
- `sandbox/` is gitignored; never `git add -A` blindly.
- `installs.json` + `sources.json` under the equipr state dir; lock is
  `$XDG_STATE_HOME/equipr/equipr.lock` (gofrs/flock).
- Records carry a content `Hash` for conflict detection.
- MCP mechanism is a new `config` mechanism (not copy/symlink).
- Copy/symlink policy is **fixed per agent** (§10.2): copy for claude-code/codex,
  symlink for opencode/pi (individual-component symlinks only).
- Conflict detection is **mechanism-aware** (copy = hash compare; symlink = target
  detached from source); MCP records skip the conflict prompt.
- `remove` (no `--purge`) leaves orphaned records for `doctor`; `uninstall` works
  from installs.json alone; skipped install conflicts keep the prior record.
- update = six reconstructed §11 steps; `--dry-run` re-fetches cache but writes
  nothing; `status` is fully read-only.
- Exit codes (§14) = 0 ok / 1 generic-usage / 2 not found / 3 conflict /
  4 environment (HOME unset, no agents) / 5 doctor-issues; `doctor` exits 5 on
  issues; mapping in `cmd/equipr/exitcode.go` + `internal/errcode` sentinels.
- `--json` on list/show/status (+doctor); `--yes` = all detected agents + all
  components, and conflict prompts auto-resolve as overwrite unless
  `--on-conflict` is explicit.
- cmd tests drive the real cobra root with a fake $HOME and override the
  exported adrg/xdg base-dir vars directly (xdg caches them at init).

---

## Commit cadence

Commit at each phase checkpoint (and meaningful sub-step), referencing the phase
(e.g. `Phase 6: --json + exit codes`). Keep the working tree clean between phases.
Update `PLAN.md` statuses + session log, and AGENTS.md gotchas/HANDOFF, at every
checkpoint.
