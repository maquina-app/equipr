# HANDOFF — start a new session at Phase 5

This file is the entry point for a brand-new session resuming `equipr`.
Read it first, then `AGENTS.md` (constraints, gotchas, HANDOFF section) and
`PLAN.md` (status tracker) and `docs/IMPLEMENTATION_PLAN.md` (task breakdown).

> ⚠️ **First, always load the repo's `AGENTS.md`** — it's the living log of
> decisions, gotchas, and traps. This file is a shortcut to the essentials; it
> does not replace AGENTS.md.

---

## Where we are

**Phases 0–4 are DONE and committed** (working tree clean, `go vet` /
`go test ./... -race` green):

- **Phase 0** scaffold (cobra CLI, stubs)
- **Phase 1** model / source detection+parse / fetchr git / version cascade /
  config XDG + sources.json / `add`, `list`, `show`
- **Phase 2** agent detection + skill/command install (`install.Run`), state
  (installs.json + flock), ui multi-select, copy/symlink policy per §10.2
- **Phase 3** MCP server install (`internal/mcpmerge` surgical JSON/TOML
  editors + `agent.InstallMCP`, per-agent config shape)
- **Phase 4** update propagation — `install.Update` (six §11 steps),
  `install.Status` (read-only), CLI `equipr update` (`--dry-run`,
  `--on-conflict=prompt|overwrite|skip|fail`) + `equipr status`,
  `ui.ConfirmOverwrite`

**Next: Phase 5 — remove / uninstall / doctor + conflict handling polish.**
See the Phase 5 task list below.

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
# bump fixture to 2.0.0 + commit, then:
./equipr update --dry-run           # reports would-update, writes nothing
./equipr update                     # re-applies everywhere
./equipr status
```

Gotcha: `sandbox/` gets a read-only module cache under `sandbox/home` (go run).
Before reusing that path: `chmod -R u+w sandbox && rm -rf sandbox/home ...`.
`sandbox/` is gitignored — never `git add -A` blindly.

---

## Phase 5 — task list (from docs/IMPLEMENTATION_PLAN.md)

- [ ] `equipr remove` (source) and `equipr uninstall` (plugin/component).
- [ ] `equipr doctor` (§13): flags a **broken symlink**, a **target agent whose
      config dir disappeared**, and an **orphaned install record** after
      `equipr remove` without `--purge`.
- [ ] Full `--on-conflict` flag behavior (§10.3) across **install** and update.
- [ ] `--purge` semantics for remove.
- [ ] Tests for the three doctor cases above.

**Phase 5 DoD:** `equipr doctor` correctly flags a broken symlink, a target
agent whose config dir disappeared, and an orphaned install record after
`equipr remove` without `--purge`.

### Notes / hooks already in place (from Phase 4)

- `install.Run` already filters out records for a (source, plugin) on re-install
  (`filterOut`); a `remove`/`uninstall` orchestration can reuse that idea.
- `install.Status` already classifies records as `ok`/`modified`/`missing` and
  detects detached symlinks (`isSymlink`) — doctor can reuse/report these.
- `update` already handles `--on-conflict` (prompt/overwrite/skip/fail) and
  drops `obsolete` records (upstream removed) **but leaves installed files in
  place** — that cleanup is `uninstall`/`doctor`'s job.
- `--on-conflict` is NOT yet wired into `install.Run` (install currently always
  overwrites a target). Phase 5 should thread it through install too.
- Records carry `SourceID`, `Plugin`, `Component`, `ComponentType`, `Agent`,
  `Mechanism`, `Target`, `SourcePath`, `Hash`.

---

## Key decisions made so far (do NOT relitigate unless the user asks)

- **The build brief (`docs/equipr-build-brief.md`) IS the authoritative spec** —
  there is no `equipr-spec.md` and none will be provided. Where the brief is
  thin, make reasonable choices, implement them, and **flag the decision** in
  AGENTS.md + the commit.
- Agent detection = config-dir existence under `$HOME`.
- `sandbox/` is gitignored; never `git add -A` blindly.
- `installs.json` + `sources.json` live under the equipr state dir; lock is
  `$XDG_STATE_HOME/equipr/equipr.lock` (gofrs/flock).
- Records carry a content `Hash` for conflict detection.
- MCP mechanism is a new `config` mechanism (not copy/symlink).
- sjson inserts new JSON keys compactly (valid; unrelated bytes preserved);
  the touched region is not reformatted.
- Copy/symlink policy is **fixed per agent** (§10.2): copy for claude-code/codex,
  symlink for opencode/pi (individual-component symlinks only, never whole-dir).
  `--mechanism` is an explicit override, not the default logic.

### Phase 4 decisions (flagged — see AGENTS.md for detail)

- The "six update steps" are **reconstructed** (spec §11 not spelled out).
- `update --dry-run` **still re-fetches the equipr cache clone** (so it can
  report would-update v1→v2) but writes nothing to installs.json / sources.json /
  agent skills / agent configs and never prompts. `status` is fully read-only.
- Conflict detection is **mechanism-aware**: copy = hash(installed target) vs
  record.Hash; symlink = target **detached** from source (content-hash would
  false-positive on every update).
- `hashOf` resolves symlinks before hashing.
- MCP records **skip the conflict prompt** on update (targeted single-key merge);
  `status` checks MCP presence by a text token match in the config file.

---

## Commit cadence

Commit at each phase checkpoint (and meaningful sub-step), referencing the phase
(e.g. `Phase 5: remove/uninstall`). Keep the working tree clean between phases.
Update `PLAN.md` statuses + session log, and AGENTS.md gotchas/HANDOFF, at every
checkpoint.
