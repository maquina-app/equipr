# equipr

`equipr` installs skills, commands, and MCP servers from **marketplaces** and
**Agent Plugins (AP)** sources into your coding agents:

| Agent | Install mechanism |
|-------|-------------------|
| `claude-code` | copy |
| `codex` | copy |
| `opencode` | symlink (individual components) |
| `pi` | symlink (individual components) |

It never registers as a native plugin and never touches a config key it doesn't
own: every write into a shared agent config file (`~/.claude.json`,
`~/.codex/config.toml`, `~/.config/opencode/opencode.json`,
`~/.config/mcp/mcp.json`) is a targeted single-key merge, so every unrelated
byte is preserved.

> Spec: `docs/equipr-build-brief.md` is the authoritative functional spec.
> `PLAN.md` tracks implementation status; `docs/IMPLEMENTATION_PLAN.md` is the
> task breakdown.

## Install

Build from source (Go 1.23+):

```sh
go build -o equipr ./cmd/equipr
```

## Commands

```
equipr add <origin>                       add a marketplace or AP source
equipr list [source-id]                   list sources, or a source's plugins
equipr show <source-id>[/plugin]          show source or plugin details
equipr install <source>/<plugin>[:<comp>] install into detected agents
equipr update                             re-fetch sources + re-apply installs
equipr remove <source-id> [--purge]       remove a source (optionally purge)
equipr uninstall <source>/<plugin>[:<comp>] remove installed files + records
equipr doctor                             check install health
equipr status                             report every recorded install
```

## Usage examples

Add a source and inspect it:

```sh
# a marketplace repo
equipr add https://github.com/maquina-app/rails-claude-code

# an Agent Plugins repo (local path or git URL)
equipr add ./path/to/ap-repo

equipr list                 # tab-separated sources
equipr list rails-claude-code   # plugins in a source
equipr show rails-claude-code/my-plugin
```

Install into all detected agents:

```sh
# interactive: pick agents and components
equipr install rails-claude-code/my-plugin

# non-interactive: all detected agents, all components, auto-accept conflicts
equipr install rails-claude-code/my-plugin --yes

# a single component into one agent
equipr install rails-claude-code/my-plugin:my-skill -a claude-code

# override the fixed per-agent mechanism (copy/symlink)
equipr install rails-claude-code/my-plugin --mechanism symlink
```

Propagate updates from the source:

```sh
equipr update                       # pull sources + re-apply every install
equipr update --dry-run             # report what would change, write nothing
equipr update --on-conflict=skip    # leave locally-modified targets alone
equipr update --on-conflict=fail    # abort on the first local modification
```

Remove and clean up:

```sh
equipr remove my-source             # drop the source; records become orphaned
equipr doctor                       # flag orphaned records / broken symlinks
equipr uninstall my-source/my-plugin  # remove files + records (works post-remove)
equipr remove my-source --purge     # drop source + records + files + cache
```

Health and status:

```sh
equipr status                       # ok / modified / missing per record
equipr doctor                       # No issues found (exit 0)
```

## Scripting: `--json`

`list`, `show`, `status`, and `doctor` accept `--json` for machine-readable
output:

```sh
equipr list --json
equipr show rails-claude-code/my-plugin --json
equipr status --json
equipr doctor --json
```

`--yes` / `-y` skips every interactive prompt: it installs into all detected
agents, installs all components, and resolves conflict prompts as *overwrite*
(an explicit `--on-conflict` still wins).

## Exit codes

§14 of the brief does not give exact numbers, so these are equipr's documented
choice:

| Code | Meaning |
|------|---------|
| `0` | success (including `doctor` with no issues) |
| `1` | generic or usage error |
| `2` | source / plugin / component not found (or nothing to uninstall) |
| `3` | conflict (`--on-conflict=fail`, or a declined overwrite that stopped the run) |
| `4` | environment / usage (`HOME` unset, no agents detected) |
| `5` | `doctor` found issues |

## Layout

State, config, and cache follow the XDG Base Directory layout:

- `$XDG_STATE_HOME/equipr/` — `sources.json`, `installs.json`, `equipr.lock`
- `$XDG_CONFIG_HOME/equipr/` — `config.toml`
- `$XDG_CACHE_HOME/equipr/` — fetched source clones

`installs.json` records carry a content hash so `update` can detect local
modifications (spec §10.3) before overwriting anything.
