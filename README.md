# equipr

`equipr` installs skills, commands, and MCP servers from **marketplaces** and
**Agent Plugins (AP)** sources into your coding agents:

| Agent | Detected by | Install mechanism |
|-------|-------------|-------------------|
| `claude-code` | `~/.claude/` or `claude` on `$PATH` | copy |
| `codex` | `~/.codex/` or `codex` on `$PATH` | copy |
| `opencode` | `~/.config/opencode/` or `opencode` on `$PATH` | symlink (individual components) |
| `pi` | `~/.pi/agent/` or `pi` on `$PATH` | symlink (individual components) |

`skills/` and `commands/` are scanned recursively, so a plugin may group them in
category directories (`skills/engineering/tdd/SKILL.md`). Each component is named
by its own directory or file — `tdd`, not `engineering-tdd`. Since that name is
what it installs as, two components resolving to the same name are reported as an
error rather than one overwriting the other.

An agent is offered as an install target when **either** signal is present: a
newly installed agent has no config dir until its first run, and a config dir
outlives an uninstalled agent. The interactive picker pre-selects every agent it
found and labels each with the evidence (`configured`, `on PATH`, or both).

It never registers as a native plugin and never touches a config key it doesn't
own: every write into a shared agent config file (`~/.claude.json`,
`~/.codex/config.toml`, `~/.config/opencode/opencode.json`,
`~/.config/mcp/mcp.json`) is a targeted single-key merge, so every unrelated
byte is preserved.

> `CLAUDE.md` (symlinked as `AGENTS.md`) is the living development log —
> constraints, gotchas, and per-phase decisions.

## Install

Build from source (Go 1.24+, matching `go.mod`):

```sh
go build -o equipr ./cmd/equipr
```

## Commands

```
equipr add <origin>                       add a source (marketplace, AP repo, npm, or archive)
equipr list [source-id|source-id/plugin]  list sources and their plugins
equipr show <source-id>[/plugin]          show source or plugin details
equipr install <source>/<plugin>[:<comp>] install into detected agents
equipr update                             re-fetch sources + re-apply installs
equipr remove <source-id> [--purge]       remove a source (optionally purge)
equipr uninstall <source>/<plugin>[:<comp>] remove installed files + records
equipr doctor                             check install health + cache integrity
equipr status                             report every recorded install
```

## Usage examples

Add a source and inspect it:

```sh
# a marketplace repo (git)
equipr add https://github.com/maquina-app/rails-claude-code

# an Agent Plugins repo (git) — local path or URL
equipr add ./path/to/ap-repo

# an npm package (fetched via `npm pack`)
equipr add some-package
#   or an explicit npm spec / a local package dir
#   (a local dir with package.json and no .git is auto-detected as npm)
equipr add npm:@scope/plugin@1.2.3

# an archive URL (zip / tar.gz / tgz, extracted from its single top-level dir)
equipr add https://example.com/releases/plugin-1.0.0.zip

# every source, with the plugins inside it and what each holds
equipr list

# one source; --components expands each plugin to its skill/command names
equipr list rails-claude-code
equipr list rails-claude-code --components

# one plugin (list accepts the plugin form and prints what `show` prints)
equipr list rails-claude-code/spec-driven-development
equipr show rails-claude-code/spec-driven-development
```

Origin detection: an explicit `npm:` prefix is npm; a URL ending
in `.zip`/`.tar.gz`/`.tgz` is an archive; a git URL / `git@` / `.git` / an
existing git repo is git; an existing dir with `package.json` and no `.git` is an
npm package; anything else is an npm package name.

Archives are extracted with path containment enforced — an entry that would
write outside the cache directory aborts the fetch — and are capped at 512 MiB.

### What equipr reads from a source

A source is either a **marketplace** (`.claude-plugin/marketplace.json` at the
repo root, plugins in subdirectories) or a single **Agent Plugins** package
(`plugin.json` at the root). An origin may name a **subdirectory** of the
fetched tree, which is how a repository holding several independent AP packages
is added one package at a time:

```sh
# explicit form — canonical, works for git, archive, and npm origins
equipr add https://github.com/mariochavez/skills#plugins/claude-md-auditor
equipr add https://github.com/mariochavez/skills#plugins/recuerd0-memory-graph

# a forge URL copied out of the browser works too (http/https only)
equipr add https://github.com/mariochavez/skills/tree/main/plugins/claude-md-auditor
```

Only the part before the `#` is fetched; the subpath selects which plugin inside
it the source refers to, and becomes the source's identity — so two plugins from
one repository do not collide on the repository name. The Agent Plugins spec
roots a plugin at a directory and defines no multi-plugin index, so this lives
entirely in the origin: the repository stays a plain collection of spec-clean
packages with nothing equipr-specific in it.

The `/tree/<ref>/<path>` form is resolved after cloning, against the refs the
clone actually has, so a branch name containing a slash splits correctly. equipr
fetches the default branch only; a URL naming any other ref is rejected with a
pointer to the explicit form rather than silently resolving against the default
branch's tree. On a local path a directory named `tree` is just a directory.

Within each plugin, equipr discovers:

| Component | Discovered at | Installed as |
|---|---|---|
| skills | `skills/<name>/SKILL.md` (immediate children only, no recursion) | `<agent skills dir>/<name>/` |
| commands | `commands/<name>.md` | `<agent skills dir>/<name>/SKILL.md` |
| MCP servers | `mcp.json` at the plugin root (`{"mcpServers": {...}}`) | a single key merged into the agent's own MCP config |

Commands are normalized to `<name>/SKILL.md` for every agent, so a plugin's flat
command files and its skills land in the same place and are discovered the same
way.

Install into all detected agents:

```sh
# interactive: pick agents and components
equipr install rails-claude-code/my-plugin

# non-interactive: all detected agents, all components, auto-accept conflicts
equipr install rails-claude-code/my-plugin --yes

# a single component into one agent (":name" and "-c name" are equivalent)
equipr install rails-claude-code/my-plugin:my-skill -a claude-code
equipr install rails-claude-code/my-plugin -c my-skill -a claude-code

# repeat -a to target several agents
equipr install rails-claude-code/my-plugin -a claude-code -a pi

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

`doctor` is read-only and reports four classes of problem:

- `orphaned-record` — an install record whose source is no longer registered
  (left behind by `equipr remove` without `--purge`)
- `vanished-config-dir` — the target agent's config dir no longer exists
- `broken-symlink` — a symlinked component points at a path that is gone
- `modified-cache` — a source's cached tree no longer matches the digest
  recorded when it was added

## Scripting: `--json`

Every command accepts `--json` for machine-readable output — `list`, `show`,
`status`, `doctor`, `update` (report), and `add`/`install`/`uninstall`/`remove`
(confirmation). Progress messages go to stderr, so stdout is pure JSON:

```sh
equipr list --json
equipr show rails-claude-code/my-plugin --json
equipr status --json
equipr update --json
# add/install/uninstall/remove also accept --json
equipr add https://example.com/releases/plugin-1.0.0.zip --json
```

`--yes` / `-y` skips every interactive prompt: it installs into all detected
agents, installs all components, and resolves conflict prompts as *overwrite*
(an explicit `--on-conflict` still wins).

## Exit codes

These are equipr's documented, stable choices — safe to branch on in scripts:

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
- `$XDG_CONFIG_HOME/equipr/` — reserved for `config.toml` (created, not yet used)
- `$XDG_CACHE_HOME/equipr/` — fetched source clones

`installs.json` records carry a content hash so `update` can detect local
modifications before overwriting anything. The check is mechanism-aware: for
copied targets equipr compares content hashes, and for symlinked targets it
treats "the user replaced the symlink with a real file or directory" as the
local modification.

## Shell completions

cobra generates completion scripts for bash, zsh, fish, and PowerShell:

```sh
# bash
source <(equipr completion bash)
# zsh
source <(equipr completion zsh)
# fish
equipr completion fish | source
```

Persist it by appending the output to your shell's rc file, or install to the
standard location (zsh): `equipr completion zsh > ${fpath[1]}/_equipr`.

## Known limitations

- **MCP manifests** are read from `mcp.json` only. A Claude Code plugin that
  declares its servers in `.mcp.json` or inline in `plugin.json` will show no
  MCP components.
- **Marketplace plugin sources** are resolved only when they point inside the
  fetched tree — a relative path (`"source": "./path"`) or a `git-subdir`-style
  object carrying one. Entries pointing at a separate `github`/`npm`/`archive`
  source are skipped and reported; the rest of the marketplace still installs.
- **No ref pinning.** Git sources are shallow-cloned from the default branch;
  there is no way to pin a tag, branch, or commit.
- **Skills are installed globally only** (each agent's personal skills dir).
  Project-scoped installs are not supported.

## Releases

Releases are cut **manually and locally from a Mac** with GoReleaser — there is
no release CI workflow. A release publishes cross-platform binaries, a Homebrew
cask, `.deb`/`.rpm` packages, and `install.sh`; macOS binaries are ad-hoc
codesigned so they run on Apple Silicon.

See `CLAUDE.md` → **Release procedure** for the full steps. The goreleaser
setup mirrors `maquina-app/recuerd0-cli`.

## Installing a release

```sh
# via Homebrew (once a release is published to maquina-app/homebrew-tap)
brew install maquina-app/tap/equipr

# curl one-liner (installs the latest GitHub release, checksum-verified)
curl -fsSL https://github.com/maquina-app/equipr/releases/latest/download/install.sh | sh
```

## Examples

Ready-to-use manifests live in [`examples/`](examples/): a single-plugin Agent
Plugins package (`ap-plugin/`) and a Claude Code marketplace (`marketplace/`).
Use them to try `equipr add` against a local path without a network fetch.
