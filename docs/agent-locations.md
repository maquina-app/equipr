# Where Claude Code, Codex, OpenCode, and Pi Look for Skills & Global Instructions

_Reference as of August 2026. Paths and symlink behavior change fast across these tools — re-check before relying on anything here for a production dotfiles setup._

---

## 1. Quick-reference table

| Tool | Global skills dir | Project skills dir | Global memory file | Project memory file | Whole-dir symlink for skills? |
|---|---|---|---|---|---|
| **Claude Code** | `~/.claude/skills/` | `.claude/skills/` | `~/.claude/CLAUDE.md` | `./CLAUDE.md` (walks up tree) | ⚠️ Unreliable — history of regressions |
| **Codex CLI** | `~/.codex/skills/` | `.codex/skills/` or `.agents/skills/` | `~/.codex/AGENTS.md` (or `AGENTS.override.md`) | `AGENTS.md`, walks up to git root | ❌ Reported broken, closed "not planned" |
| **OpenCode** | `~/.config/opencode/skills/` **+** `~/.claude/skills/` **+** `~/.agents/skills/` | `.opencode/skills/` **+** `.claude/skills/` **+** `.agents/skills/` | `~/.config/opencode/AGENTS.md` (falls back to `~/.claude/CLAUDE.md`) | `AGENTS.md` / `CLAUDE.md`, walks up | ✅ Works (Bun glob, `follow: true`) |
| **Pi** (pi.dev) | `~/.pi/agent/skills/` **+** `~/.agents/skills/` | `.pi/skills/` **+** `.agents/skills/` (walks up to git root) | `~/.pi/agent/AGENTS.md` (or `CLAUDE.md`) | `AGENTS.md` in repo root | ✅ Works (resolves via `realpathSync`, dedupes) |

**Individual per-skill symlinks** (a single skill folder symlinked into the tool's skills dir, vs. symlinking the whole `skills/` directory) are the one pattern that works reliably **everywhere**, including Claude Code and Codex. That distinction matters — see §3.

---

## 2. Per-tool detail

### Claude Code
- **Global skills:** `~/.claude/skills/<skill-name>/SKILL.md`
- **Project skills:** `.claude/skills/<skill-name>/SKILL.md`
- **Global memory:** `~/.claude/CLAUDE.md`
- **Project memory:** `./CLAUDE.md`, checked walking up the directory tree
- **Enterprise/managed policy** (highest precedence, rarely used by individuals): `/Library/Application Support/ClaudeCode/CLAUDE.md` (macOS), `/etc/claude-code/CLAUDE.md` (Linux), `C:\ProgramData\ClaudeCode\CLAUDE.md` (Windows)
- **Symlinks — skills:** As of Claude Code v2.1.203+, a `<skill-name>` entry inside `~/.claude/skills/` (or the project/enterprise equivalents) **can be a symlink to a directory elsewhere**, and Claude Code follows it, deduping if the same target is reachable from more than one location. This is documented and supported.
  - What's *not* reliable: symlinking the **entire** `~/.claude/skills` directory to another location. Multiple GitHub issues (#25367, #37590, #38051, #14836) show this breaking discovery across versions — sometimes the skill executes but doesn't show in `/skills`, sometimes it's silently skipped after a security-related regression. Treat whole-directory symlinking as fragile.
- **Symlinks — CLAUDE.md:** Reading a symlinked `CLAUDE.md` works fine. Writing to it through Claude Code's own `Edit`/`Write` tools currently fails ("Refusing to write through symlink") — a known bug as of June 2026 (issue #66559). Fine for `ln -sf` from a synced dotfiles copy that you edit manually; less fine if you want Claude itself to edit `CLAUDE.md` via a symlink.
- **AGENTS.md:** Claude Code does **not** natively read `AGENTS.md`. If you want one shared file, symlink `CLAUDE.md -> AGENTS.md` (subject to the write caveat above) or maintain both.

### Codex CLI (OpenAI)
- **Global skills:** `~/.codex/skills/<skill-name>/SKILL.md`
- **Project skills:** `.codex/skills/` or `.agents/skills/` (sources vary; both are commonly referenced — `.codex/skills/` is Codex-native, `.agents/skills/` is the cross-tool convention Codex also honors)
- **Global memory:** `~/.codex/AGENTS.md`; if `~/.codex/AGENTS.override.md` exists, it takes priority and `AGENTS.md` is ignored (only the first non-empty file at a given level is used)
- **Project memory:** `AGENTS.md` (or `AGENTS.override.md`), discovered walking from the git root down to your cwd
- **Symlinks — skills:** Mixed picture:
  - **Individual skill-folder symlinks** into `~/.codex/skills/<name>/` are supported and were explicitly fixed (openai/codex#8801 — added cycle protection and traversal limits).
  - **Whole-directory symlinks** (`~/.codex/skills` or `.agents/skills` itself being a symlink) do **not** reliably work — issue #11314 reports zero skills discovered until you replace the symlink with a real directory, and community tracking (mid-2026) notes symlink-on-the-skills-tree reports have generally been closed as "not planned."
- **Symlinks — AGENTS.md / workspace:** As of Codex CLI v0.138 (June 8, 2026), a fix landed for AGENTS.md resolution when your **workspace itself** sits behind a symlink (e.g., `~/work` pointing at an external drive, or an SSHFS mount) — that's a different issue from skill-directory symlinking and is now resolved.

### OpenCode
- **Global skills — checks three locations, in order of its own precedence:**
  1. `~/.config/opencode/skills/<name>/SKILL.md` (OpenCode-native)
  2. `~/.claude/skills/<name>/SKILL.md` (Claude Code compatibility)
  3. `~/.agents/skills/<name>/SKILL.md` (cross-tool standard)
- **Project skills — same three-way pattern, walking up to the git worktree root:** `.opencode/skills/`, `.claude/skills/`, `.agents/skills/`
- **Global memory:** OpenCode-native `~/.config/opencode/AGENTS.md`. If that doesn't exist, it falls back to `~/.claude/CLAUDE.md` (Claude Code compatibility). First match wins — if both `AGENTS.md` and `CLAUDE.md` exist at the same scope, `AGENTS.md` wins.
- **Project memory:** `AGENTS.md` or `CLAUDE.md`, walked up from cwd.
- **Disabling the Claude Code compatibility layer:** `OPENCODE_DISABLE_CLAUDE_CODE=1` (all), `OPENCODE_DISABLE_CLAUDE_CODE_PROMPT=1` (just `~/.claude/CLAUDE.md`), `OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=1` (just `.claude/skills`).
- **Symlinks:** OpenCode scans with Bun's `Glob.scan({ follow: true })`, so both whole-directory and individual-folder symlinks generally work — including the common dotfiles pattern of `.claude/skills` being a symlink to a shared submodule. One known edge case (issue #18848): inside a **sandboxed session spawned from a git worktree**, symlink-following can regress even though the main session finds skills fine. Not a concern for normal interactive use.

### Pi (pi.dev, `earendil-works/pi`)
- **Global skills:** `~/.pi/agent/skills/` **and** `~/.agents/skills/` (both scanned)
  - In `~/.pi/agent/skills/`, a loose root-level `.md` file is treated as its own skill.
  - In `~/.agents/skills/`, root `.md` files are ignored — only `<name>/SKILL.md` folders count.
- **Project skills** (only after you trust the project folder): `.pi/skills/` and `.agents/skills/`, searched from cwd up to the git repo root.
- **Global memory:** `~/.pi/agent/AGENTS.md` (Pi also reads `CLAUDE.md` as a fallback name). There's also `~/.pi/agent/APPEND_SYSTEM.md` for rules you want appended to the system prompt itself, separate from AGENTS.md.
- **Project memory:** `AGENTS.md` in the repo root; `/reload` inside a session picks up edits without restarting.
- **Using Claude Code / Codex skills directly, no copying:** Pi's `settings.json` accepts a `skills` array of extra paths:
  ```json
  { "skills": ["~/.claude/skills", "~/.codex/skills"] }
  ```
  This is arguably the cleanest cross-tool story of the four — you don't even need to symlink, just point Pi at the other tool's directory.
- **Symlinks:** Confirmed in source (`packages/coding-agent/src/core/skills.ts`) — Pi resolves every discovered skill's real path via `canonicalizePath`/`realpathSync` and dedupes on that, specifically so symlinked skills (individually or via a fully-symlinked `skills/` directory) don't show up twice. The Pi team's own dotfiles pattern is to `rm -rf ~/.pi/agent/skills && ln -s $REPO/skills ~/.pi/agent/skills` — i.e., whole-directory symlinking is the *officially demonstrated* pattern. (One cosmetic bug, #3405: if `~/.pi/agent/skills` is symlinked to `~/.agents/skills` — a location Pi *also* scans natively — skills can double-list in `pi config`, though not at runtime. Avoid symlinking one native Pi location to another native Pi location; symlinking to an external repo is fine.)

---

## 3. Your `~/my-agents/skills` idea — does it work?

Yes, with one adjustment: **symlink individual skill folders in, don't symlink the whole `skills/` directory into Claude Code or Codex.**

```
~/my-agents/skills/
├── git-commit-writer/
│   └── SKILL.md
├── pdf-tools/
│   └── SKILL.md
└── env-doctor/
    └── SKILL.md
```

Then, per tool:

```bash
# Claude Code — symlink each skill individually (documented as supported, v2.1.203+)
for d in ~/my-agents/skills/*/; do
  n=$(basename "$d")
  ln -s "$d" ~/.claude/skills/"$n"
done

# Codex — same pattern, individual folders (whole-dir symlink is the one that breaks)
for d in ~/my-agents/skills/*/; do
  n=$(basename "$d")
  ln -s "$d" ~/.codex/skills/"$n"
done

# OpenCode — no action needed if you've already symlinked into ~/.claude/skills above;
# OpenCode reads that location natively. Or symlink the whole dir directly if you'd rather
# not depend on the Claude Code compat layer:
ln -s ~/my-agents/skills ~/.config/opencode/skills

# Pi — cleanest option, no symlinks at all: point settings.json at your real folder
# ~/.pi/agent/settings.json
# { "skills": ["~/my-agents/skills", "~/.claude/skills"] }
# Or, if you prefer symlinking like the Pi team's own dotfiles do:
ln -s ~/my-agents/skills ~/.pi/agent/skills
```

**Why not just symlink the whole directory everywhere?** Claude Code and Codex CLI have both shipped versions where a symlinked *top-level* skills directory silently fails discovery (security-related symlink-resolution changes in Claude Code's case; an unimplemented traversal case in Codex's). Per-skill symlinks sidestep this because both tools' discovery code walks the *real* `~/.claude/skills/` or `~/.codex/skills/` directory itself (a real directory, so `readdir` behaves normally) and only needs to follow a symlink one level down to each skill's target — which is the case that's actually supported and tested.

OpenCode and Pi don't have this limitation — both dereference symlinks robustly at any depth — so whole-directory symlinking is fine for them specifically.

---

## 4. Global `CLAUDE.md` / `AGENTS.md` — one file for everything?

If you want a single global instructions file shared across all four tools:

```bash
mkdir -p ~/my-agents
# write your real instructions here
$EDITOR ~/my-agents/AGENTS.md

ln -sf ~/my-agents/AGENTS.md ~/.codex/AGENTS.md          # Codex reads it natively
ln -sf ~/my-agents/AGENTS.md ~/.config/opencode/AGENTS.md # OpenCode reads it natively
ln -sf ~/my-agents/AGENTS.md ~/.pi/agent/AGENTS.md         # Pi reads it natively (or CLAUDE.md name)
ln -sf ~/my-agents/AGENTS.md ~/.claude/CLAUDE.md           # Claude Code needs the CLAUDE.md filename
```

Caveats:
- The last symlink means Claude Code can **read** `~/.claude/CLAUDE.md` fine, but if you ask Claude Code itself to *edit* its own global memory file (e.g., via `/memory` or a direct edit request), it will currently refuse to write through the symlink (§2, Claude Code notes). Edit `~/my-agents/AGENTS.md` directly instead when using Claude Code.
- All four read/write/reload mechanics assume the target file exists at symlink-creation time — recreate the symlink if you ever regenerate `~/my-agents/AGENTS.md` from a template that deletes-and-rewrites rather than editing in place.

---

## 5. Global MCP server configuration

MCP config is where the four tools diverge the most — different filenames, different formats (JSON vs TOML), different keys (`mcpServers` vs `mcp`), and — unlike skills — **no native cross-tool compatibility layer** between them. OpenCode's Claude Code compatibility covers `CLAUDE.md` and `.claude/skills/`, but it does **not** extend to `~/.claude.json`'s MCP servers; each tool wants its own file.

| Tool | Global (user) config | Format / key | Project config | Precedence (low → high) |
|---|---|---|---|---|
| **Claude Code** | `~/.claude.json` (`--scope user`) | JSON, `mcpServers` | `.mcp.json` (`--scope project`) | claude.ai connectors → plugin-provided → user → project → local |
| **Codex CLI** | `~/.codex/config.toml` | TOML, `[mcp_servers.<name>]` | `.codex/config.toml` (trusted projects only) | system (`/etc/codex/`) → user → project |
| **OpenCode** | `~/.config/opencode/opencode.json` | JSON, `mcp` (`type: "local"` / `"remote"`) | `opencode.json` / `.jsonc` in project root | remote org defaults (`.well-known/opencode`) → global → project |
| **Pi** (via `pi-mcp-adapter`) | `~/.config/mcp/mcp.json` (cross-tool) or `~/.pi/agent/mcp.json` (Pi-only override) | JSON, `mcpServers` (Claude-compatible) | `.mcp.json` (cross-tool) or `.pi/mcp.json` (Pi override) | `~/.config/mcp/mcp.json` → `~/.pi/agent/mcp.json` → `.mcp.json` → `.pi/mcp.json` |

### Claude Code
- **User scope (global):** `claude mcp add --scope user --transport http <name> <url>` writes into `~/.claude.json`, in a section that applies to every project.
- **Local scope (default when you omit `--scope`):** also written to `~/.claude.json`, but nested under the specific project's path — private to you, active only in that one project. Easy to mix up with user scope since it's the same file.
- **Project scope:** `claude mcp add --scope project ...` writes `.mcp.json` at the project root — meant to be committed to git so the whole team gets the same servers. Claude Code prompts for approval the first time a project's `.mcp.json` is seen.
- **Enterprise/managed:** a `managed-mcp.json` deployed to the same system-wide directories as the managed `CLAUDE.md` (§2), with `allowedMcpServers` / `deniedMcpServers` glob policies that individual users can't override.
- **Full precedence when a name collides across scopes:** local > project > user > plugin-provided > claude.ai connectors.
- Check status any time with `/mcp` inside a session, or `claude mcp list` from the shell.

### Codex CLI
- **Global:** `~/.codex/config.toml`, TOML tables under `[mcp_servers.<name>]` (`command`/`args` for stdio, `url` for Streamable HTTP).
- **Project:** `.codex/config.toml` — but Codex only loads project-local config for **trusted** projects; an untrusted project's MCP entries are ignored, so for anything you want active everywhere regardless of trust state, put it in the global file instead.
- **System-wide (enterprise):** `/etc/codex/config.toml`, plus an optional `/etc/codex/requirements.toml` that can hard-restrict which servers are permitted (`allowed_servers = [...]`, `block_external_http = true`) — enforced after all other config, can't be overridden by the user.
- **Shared surface:** the same `config.toml` backs the Codex CLI, the ChatGPT desktop app's MCP settings, and the Codex IDE extension when they run on the same machine — configure once, all three pick it up.
- CLI: `codex mcp add`, `codex mcp list`, `codex mcp login <name>` (OAuth), `codex doctor` to diagnose a broken config.

### OpenCode
- **Global:** `~/.config/opencode/opencode.json` (the legacy `~/.opencode.json` still works too). Uses the `mcp` key, not `mcpServers` — and each entry needs an explicit `"type": "local"` (with `command` as an *array*, e.g. `["bun", "x", "some-server"]`) or `"type": "remote"` (with `url`), unlike Claude Code where `type` can often be inferred.
- **Project:** `opencode.json` / `opencode.jsonc` in the project root — merges with (doesn't replace) the global file, with project values winning on conflicts.
- **Org-managed defaults:** organizations can serve default MCP config from a `.well-known/opencode` endpoint, fetched automatically on provider auth — this forms the base layer that global and project config can override, e.g. to flip a company server from `enabled: false` to `true` locally.
- **Toggling without removing:** `"tools": { "my-mcp*": false }` disables a whole server (or a glob of them) as a tool without deleting its config — handy for a large personal server list you only want active in specific agents.
- **Gotcha:** OpenCode does *not* read Claude Code's `~/.claude.json` or `.mcp.json` for MCP servers the way it does for skills/`CLAUDE.md` — you configure MCP separately for OpenCode. (Some third-party wrapper projects, like `oh-my-opencode`, do layer in `.mcp.json` importing — that's a plugin behavior, not core OpenCode.)

### Pi — via the `pi-mcp-adapter` plugin
Pi has no built-in MCP client; MCP support comes entirely from the `pi-mcp-adapter` package (`pi install npm:pi-mcp-adapter`, or add it as an extension). Once installed, it reads a small stack of files, richest-to-narrowest:
- **`~/.config/mcp/mcp.json`** — the adapter's *preferred* location, deliberately tool-agnostic so it can be the one file multiple MCP-aware CLIs eventually converge on. It also checks `~/.agents/mcp.json` and `~/.agents/mcp/mcp.json` as equivalents of that same idea.
- **`<Pi agent dir>/mcp.json`** — `~/.pi/agent/mcp.json` by default (or `$PI_CODING_AGENT_DIR/mcp.json` if you've relocated Pi's home) — a Pi-specific global override layer on top of the shared file.
- **`.mcp.json`** in the project — the cross-tool project-scoped file (same filename Claude Code project-scope writes to).
- **`.pi/mcp.json`** — Pi's own project-scope override.

All four use the same Claude-Code-compatible `{ "mcpServers": { "<name>": { "command": ..., "args": [...] } } }` shape, so a server block copy-pastes cleanly between Pi and Claude Code without translation — unlike OpenCode's differently-shaped `mcp` key.

- **Discovering (not auto-loading) other tools' configs:** run `/mcp setup` inside Pi, or `pi-mcp-adapter init` from the shell, and it scans for host-specific configs — Claude Code's `~/.claude.json`, Codex's `config.toml`, etc. — and offers to add compatibility imports. It does **not** load them automatically; you opt in explicitly (`pi-mcp-adapter init --discover-host-configs`, or accept the prompt in `/mcp setup`).
- **Lazy connections:** unlike the other three, servers here don't connect at Pi startup by default — the adapter connects on first tool call, and caches tool metadata so search/describe work even before a live connection. Set `"lifecycle": "lazy" | "eager"` per server to change that.

### Practical takeaway
If you want one MCP server list shared across all four tools with the least duplication:
1. Write your server definitions once in `~/.config/mcp/mcp.json` (the tool-agnostic path `pi-mcp-adapter` already prefers).
2. Symlink or `pi-mcp-adapter init --discover-host-configs`-import that into Pi — effectively free, since Pi already looks there first.
3. For Claude Code and Codex, there's no shortcut to reading a third-party path natively — script a small converter (JSON → JSON for Claude Code's `~/.claude.json`, JSON → TOML for Codex's `config.toml`) or just accept maintaining those two by hand; they're usually short lists.
4. For OpenCode, same story — hand-maintain `~/.config/opencode/opencode.json`'s `mcp` block, remembering the `type` field and array-form `command`.
