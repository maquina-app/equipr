# PLAN — equipr implementation status tracker

Plan manager. Authoritative status of what is implemented. Update this file at
every commit/phase checkpoint. Detailed tasks live in `docs/IMPLEMENTATION_PLAN.md`;
constraints & gotchas in `AGENTS.md`.

Legend: ⬜ not started · 🟡 in progress · ✅ done

---

## BLOCKERS

| # | Status | Issue |
|---|--------|-------|
| B1 | 🟡 | `docs/equipr-spec.md` is **missing**. All phase detail that references spec sections (§4,§5,§6,§7,§9,§10,§11,§13,§14) is on hold pending this doc. |
| B2 | ⬜ | Confirm full command list + flags for the Phase 0 stub from spec §13. |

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
| model types | ⬜ |
| source type detection + parsing | ⬜ |
| fetchr git | ⬜ |
| version cascade | ⬜ |
| config XDG + sources.json | ⬜ |
| add/list/list<id>/show | ⬜ |
| **Phase 1 DoD** | ⬜ |

## Phase 2 — Agent detection + skill/command install
| Task | Status |
|------|--------|
| agent detection + path/format | ⬜ |
| skill install (copy/symlink policy) | ⬜ |
| command → SKILL.md normalization | ⬜ |
| ui multi-select | ⬜ |
| state installs.json + flock | ⬜ |
| install <source>/<plugin>[:<component>] | ⬜ |
| **Phase 2 DoD** | ⬜ |

## Phase 3 — MCP server install
| Task | Status |
|------|--------|
| mcpmerge JSON editor | ⬜ |
| mcpmerge TOML editor | ⬜ |
| golden-file tests per agent | ⬜ |
| wire MCP into install | ⬜ |
| **Phase 3 DoD** | ⬜ |

## Phase 4 — Update propagation
| Task | Status |
|------|--------|
| update six steps | ⬜ |
| lazy re-fetch | ⬜ |
| conflict hash check | ⬜ |
| auto re-apply | ⬜ |
| dry-run / status | ⬜ |
| **Phase 4 DoD** | ⬜ |

## Phase 5 — Remove/uninstall/doctor + conflicts
| Task | Status |
|------|--------|
| remove / uninstall | ⬜ |
| doctor | ⬜ |
| --on-conflict behavior | ⬜ |
| --purge | ⬜ |
| **Phase 5 DoD** | ⬜ |

## Phase 6 — Scripting/polish
| Task | Status |
|------|--------|
| --json output | ⬜ |
| exit codes | ⬜ |
| --yes | ⬜ |
| README usage | ⬜ |
| --help reconciliation | ⬜ |
| every command tested | ⬜ |
| **Phase 6 DoD** | ⬜ |

---

## Session log

- **Session 1**: Read build brief + the two provided docs. Created git repo,
  scaffold dirs, moved workflows, renamed docs, wrote AGENTS.md + implementation
  plan + this plan manager. **Identified blocker B1 (missing equipr-spec.md).**
