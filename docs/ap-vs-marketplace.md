# Mapping Anthropic's Plugin/Marketplace Spec onto Agent Plugins v1.0.0

_Comparing [agent-plugins.org/specification](https://agent-plugins.org/specification) (Agent Plugins v1.0.0, Working Draft) against Anthropic's [plugin marketplace docs](https://code.claude.com/docs/en/plugin-marketplaces) and [plugins reference](https://code.claude.com/docs/en/plugins-reference) for Claude Code, as of August 2026._

---

## The headline finding

**Agent Plugins v1 has no marketplace concept at all.** Its normative scope stops at the plugin *package* — a directory with `plugin.json`, optionally `skills/` and `mcp.json` — and a *client* that can load one from a filesystem path (§11.1.1: "Can load a plugin from a directory path"). There is no catalog format, no source-fetching (git/npm/archive), no versioning-across-a-registry, no install scopes, no team-distribution story anywhere in the spec.

Anthropic's `marketplace.json` — name/owner/plugin-array/source-types (`github`, `url`, `git-subdir`, `npm`, `archive`)/version resolution/install scopes/`renames`/managed restrictions — is an entire distribution layer **sitting on top of** a plugin format, and none of it maps onto anything in Agent Plugins. If you're looking for the AP equivalent of `marketplace.json`, there isn't one to map to.

So this document has two very different kinds of mapping in it:
- **§1–§7**: the plugin *package* layer, where real overlap exists — manifest, component discovery, skills, MCP servers, extensibility, versioning, conformance. Here Claude Code and AP describe recognizably the same territory, with specific field-level and semantic differences documented below.
- **§8**: the marketplace *distribution* layer, which is 100% Anthropic-specific with nothing on the AP side to map to.

**The single biggest practical incompatibility**, even within the shared package layer: **the manifest lives at a different path.** AP requires `plugin.json` at the plugin root. Claude Code requires `.claude-plugin/plugin.json` — one directory level down, inside a dot-directory. Neither client would discover the other's manifest without translation. Everything below assumes that gap is bridged; in practice it's the first thing a cross-compatible plugin author has to solve.

---

## 1. Manifest location and loading

| | Agent Plugins v1 (§5.1) | Claude Code |
|---|---|---|
| Manifest path | `plugin.json` at plugin root | `.claude-plugin/plugin.json` |
| Manifest optional? | Required — clients MUST check for it | Optional — Claude Code auto-discovers components in default locations and derives the name from the directory if absent |
| Load order | Manifest loaded and validated *before* component discovery | Same general order, but manifest is optional so discovery can proceed without one |

**Verdict: structural mismatch.** This is the compatibility blocker mentioned above. A plugin authored to the AP layout (`plugin.json` at root) is invisible to Claude Code, and a Claude Code plugin (`.claude-plugin/plugin.json`) is invisible to an AP-conformant client, unless something in the packaging step places a copy at both paths.

## 2. Manifest schema — open vs. closed

| | Agent Plugins v1 (§5.2) | Claude Code |
|---|---|---|
| Schema shape | **Closed.** Only `$schema`, `name`, `version`, `description`, `author`, `homepage`, `repository`, `license`, `keywords`, `extensions` are permitted at top level | **Open.** Any top-level field is accepted; unrecognized ones are reported as non-fatal warnings and ignored |
| Unknown field handling | MUST report and ignore an unknown *top-level* field; MUST NOT assign it semantics — but this is the *only* non-fatal schema violation besides a non-object `extensions` | Ignored by design, explicitly so a `plugin.json` can double as a VS Code extension manifest, an npm `package.json`, or an MCPB/DXT manifest at the same time |
| Wrong-type required field | Fatal — reject the plugin, discover nothing | Fatal for most fields (plugin fails to load); `experimental` and `metadata` degrade to a warning instead if given the wrong type |
| `$schema` field | **Normative and load-bearing.** Its value selects which spec version's validation/interpretation rules apply; an unrecognized value is a hard reject (§5.2, §10.1) | **Decorative only.** "Claude Code ignores this field at load time" — present purely for editor autocomplete |
| Strictness tooling | None described (conformance is binary: valid or rejected) | `claude plugin validate --strict` turns warnings into errors, opt-in, for CI |

**Verdict: opposite philosophies.** AP's closed schema exists specifically to enable strict validation and typo detection, with **client-specific data corralled into `extensions`** so it can never collide with a future core field. Claude Code's open schema exists specifically to let one manifest file be legible to *multiple, unrelated tools at once* without any of them needing a reserved namespace — the tradeoff is that Claude Code can't distinguish "a typo of a real field" from "a field belonging to some other ecosystem" without the `--strict` flag's fuzzy-match suggestion.

## 3. Required and metadata fields

| Field | Agent Plugins v1 | Claude Code | Match? |
|---|---|---|---|
| `name` | Required. 1–64 chars, `a-z0-9-.`, must start/end alphanumeric, no `--`/`..` (§5.5) | Required if a manifest exists at all. "kebab-case, no spaces" is documented guidance; validator only *warns* (`Plugin name "x" is not kebab-case`), doesn't reject | Same intent, AP enforces it, Claude Code doesn't |
| `$schema` | Required, normative | Optional, decorative | Same field name, different weight class |
| `version` | Optional, SemVer RECOMMENDED, "used for update checks and cache freshness" | Optional, SemVer RECOMMENDED, feeds a 5-tier [version-resolution cascade](#8-the-marketplace-layer-anthropic-only) that AP has no equivalent of | Name/type match; resolution mechanics diverge because AP has no registry to resolve against |
| `description`, `author`, `homepage`, `repository`, `license`, `keywords` | Optional, same shapes (`author` is `{name, email, url}`) | Optional, same shapes | Close match |
| `displayName` | *No equivalent* | Optional — separate human-facing label so `name` can stay a stable identifier while display text changes | Claude Code-only |
| `metadata` | *No equivalent* (closest is namespaced `extensions`, see §5) | Optional free-form object, explicitly "Claude Code doesn't read it" | Superficially similar purpose (arbitrary catalog data) but **not namespaced** — see §5 below |
| `defaultEnabled` | *No equivalent* — AP has no enable/disable lifecycle concept | Optional boolean, controls install-time enable state | Claude Code-only (follows from having an install/enable lifecycle AP doesn't define) |
| `dependencies` | *No equivalent* — AP defines no plugin-to-plugin dependency mechanism | Optional array, plugin names with optional semver constraints | Claude Code-only |
| `userConfig`, `channels` | *No equivalent* | Optional — user-prompted config values and message-channel bindings | Claude Code-only |

## 4. Component discovery: the scope gap

This is where "why only Agent Skills and MCP in v1?" (AP's own design-decision note) becomes the whole story.

| Component type | Agent Plugins v1 | Claude Code |
|---|---|---|
| **Skills** | ✅ Defined (§7.1) | ✅ Defined |
| **MCP servers** | ✅ Defined (§7.2) | ✅ Defined |
| Agents/subagents | ❌ Out of scope for v1 ("too client-specific... until formats converge") | ✅ `agents/` directory, full frontmatter schema (`model`, `effort`, `maxTurns`, `tools`, `skills`, `isolation`, etc.) |
| Hooks | ❌ Out of scope | ✅ `hooks/hooks.json` — 30+ lifecycle events, 5 hook types (`command`, `http`, `mcp_tool`, `prompt`, `agent`) |
| LSP servers | ❌ Out of scope (though AP's own design notes mention LSP as a considered-but-deferred type) | ✅ `.lsp.json` — full language-server config incl. crash/restart policy |
| Commands (flat skill files) | ❌ No equivalent | ✅ `commands/` — legacy flat-`.md` alternative to `skills/` |
| Output styles, themes, monitors, workflows, channels | ❌ No equivalent | ✅ All defined, several marked `experimental` |
| Plugin-added executables (`bin/`) | ❌ No equivalent | ✅ Added to the Bash tool's `PATH` while the plugin is enabled |

Per AP's own **Design Decisions** appendix: *"Other proposed component types — such as commands, hooks, agents, rules, and LSP servers — remain too client-specific for a stable portable contract and are outside the v1 format until their formats converge."* Claude Code is, in effect, one of the "client-specific" implementations that formats haven't converged with yet — it's not failing to implement AP's broader vision, it's that AP v1 deliberately stopped short of standardizing most of what Claude Code plugins actually do.

**Practical reading:** a conformant AP client only ever needs to understand skills and MCP servers. A Claude Code plugin that leans on agents, hooks, or LSP servers has no portable representation in AP v1 at all — those parts of the plugin simply don't exist from an AP client's point of view, the same way AP §11.3 says an unsupported component type must be silently ignored, not treated as an error.

## 5. Skills discovery

| | Agent Plugins v1 (§7.1) | Claude Code |
|---|---|---|
| Fixed location | `skills/` | `skills/` (default), plus custom paths via manifest `skills` field |
| Discovery depth | Immediate child directories containing `SKILL.md` only — explicitly **MUST NOT** recurse deeper | Same base behavior for `skills/`, but Claude Code layers on: a single root-level `SKILL.md` with no `skills/` folder is auto-loaded as a one-skill plugin; `commands` field for flat `.md` files; `skills` manifest field *adds to* the default scan rather than replacing it (except one marketplace-root edge case) |
| Skill format authority | Defers entirely to the separate [Agent Skills specification](https://agentskills.io/specification) — AP only defines *discovery*, not the `SKILL.md` format | Same `SKILL.md`/frontmatter format, same deferral in practice (this is the one place both specs point at the same external standard and actually agree) |
| Invalid skill handling | Skip that skill, continue loading others, SHOULD report (§7.1) | Same behavior in practice (`claude plugin validate` reports YAML frontmatter errors per-file without failing the whole plugin) |

**Verdict: closest match in either spec.** Both defer skill *format* to the same external Agent Skills spec, and both non-recursive, skip-and-continue discovery behaviors line up well. The difference is additive — Claude Code supports more entry shapes (root `SKILL.md`, `commands/`) than AP's single fixed pattern.

## 6. MCP server configuration

### 6.1 Location and top-level shape

| | Agent Plugins v1 (§7.2.1) | Claude Code |
|---|---|---|
| Fixed path | `mcp.json` (no leading dot) at plugin root — **the only** place MCP config can live; inline `plugin.json` declaration is explicitly disallowed | `.mcp.json` (**leading dot**) at plugin root, **or** inline `mcpServers` field in `plugin.json`, **or** a custom path/array/object via the manifest's `mcpServers` field |
| Top-level shape | Closed object: only `$schema` and `mcpServers` permitted | No closed-schema requirement documented; standard `{"mcpServers": {...}}` shape, no `$schema` requirement |
| `$schema` requirement | Required, must match `plugin.json`'s declared AP version, mismatch invalidates the MCP config (not the whole plugin) | No equivalent — Claude Code's plugin-level MCP config carries no version-declaration field |
| Merge behavior | N/A — single fixed source | Multiple sources (`.mcp.json` + inline + custom paths) combine under Claude Code's own stated "own merge rules" |

**Even the filename differs** (`mcp.json` vs `.mcp.json`) — worth flagging since it's exactly the kind of thing that breaks a naive cross-tool packaging script.

### 6.2 stdio transport fields

| Field | Agent Plugins v1 | Claude Code |
|---|---|---|
| `type` | Required, closed enum incl. `"stdio"` | Not required to be explicit for stdio in plugin context (inferred from presence of `command`, consistent with general Claude Code MCP config behavior) |
| `command` | Must be a **single executable token** — either a bare name (platform search rules) or a `./`-prefixed plugin-relative path. Explicitly **not** shell-interpretable; **no placeholder expansion permitted in `command`** | Can be a bare command (`npx`, `node`) *or* a path built directly from `${CLAUDE_PLUGIN_ROOT}` — and unlike AP, Claude Code **does** substitute `${CLAUDE_PLUGIN_ROOT}`/`${CLAUDE_PLUGIN_DATA}`/`${CLAUDE_PROJECT_DIR}` inside `command` itself |
| `args`, `env` | Optional, `${PLUGIN_ROOT}`/`${PLUGIN_DATA}` expand inside string values | Optional, same idea — `${CLAUDE_PLUGIN_ROOT}`/`${CLAUDE_PLUGIN_DATA}`/`${CLAUDE_PROJECT_DIR}` expand here too |
| `cwd` | Optional; when omitted, MUST default to plugin root; when present, restricted to plugin-relative, `${PLUGIN_ROOT}`-rooted, or `${PLUGIN_DATA}`-rooted forms, each with containment enforcement | Not explicitly documented as defaulting to plugin root in the fetched reference — Claude Code's MCP servers are commonly invoked with an absolute `${CLAUDE_PLUGIN_ROOT}`-based command instead of relying on `cwd` |

**Verdict: same shape, looser rules.** AP treats `command` as a security boundary — one token, no shell semantics, no expansion, so a plugin can't smuggle a shell command through a config field. Claude Code treats `${CLAUDE_PLUGIN_ROOT}` substitution in `command` as a convenience, without the same one-token/no-expansion constraint spelled out normatively. Functionally similar plugins can be written either way, but an AP-conformant client would reject a Claude-Code-style `command` value that isn't a bare name or `./`-relative path.

### 6.3 Remote transports (HTTP/SSE)

| | Agent Plugins v1 | Claude Code |
|---|---|---|
| Transport types | `streamable-http`, `sse` (deprecated, OPTIONAL for clients to support) | `http`/`streamable-http` (alias), `sse` (deprecated), plus **`ws`** — a fourth transport AP doesn't define at all |
| `url` constraints | Absolute HTTP/HTTPS, no userinfo, no fragment; HTTPS required except loopback/IP-literal hosts | Not documented with the same normative constraints in the plugin reference — general Claude Code MCP docs describe `url`/`type` requirements but not AP's userinfo/fragment/HTTPS-except-loopback rules |
| `headers` | Fixed strings only — **no placeholder or env-var expansion permitted**, explicit "not a portable secret mechanism," client-generated headers win on collision | `${CLAUDE_PLUGIN_ROOT}` etc. **do** expand in `headers`, and Claude Code additionally supports `headersHelper` — a script-based **dynamic** header mechanism for custom auth that AP has no concept of at all |
| OAuth/credentials | Explicitly **out of scope** for v1 — "Authorization discovery, user interaction, and credential storage are client-managed" | Claude Code has a documented interactive OAuth flow (`/mcp` menu) — a fully client-managed feature that happens to satisfy AP's "client-managed" escape hatch, just with much more built out than AP describes |

**Verdict: AP is intentionally minimal here; Claude Code is a superset with a genuine extra capability** (`headersHelper`, `ws` transport) that has no AP-side analog to map to — not a gap in Claude Code's implementation, just territory AP hasn't specified yet.

### 6.4 Failure isolation

Both specs converge on the same instinct even though only one states it as a formal rule:

- AP §7.2.2 is explicit and numbered: invalid top-level `mcp.json` → disable MCP for that plugin, keep loading other components; invalid individual server entry → skip that server only; unsupported transport → skip that server only; connection/handshake failure → skip, don't block the rest.
- Claude Code's docs describe the same *behavior* piecemeal rather than as one formal rule set — e.g., for LSP servers: "Claude Code skips a server whose configuration is invalid... the other configured servers still start," and generally, a malformed `hooks/hooks.json` is called out as the one component whose failure **does** block the whole plugin (an AP-style "component-level isolation" exception Claude Code documents explicitly).

## 7. Client extensions vs. `metadata` — different collision-avoidance strategies

| | Agent Plugins v1 (§8) | Claude Code |
|---|---|---|
| Mechanism | `extensions` object in `plugin.json`, keyed by **reverse-domain namespace** (e.g. `com.example.client`), *and/or* a top-level directory with that exact name | A single flat `metadata` object, **not namespaced at all** — "free-form object for your own fields, such as entitlement or catalog data" |
| Collision avoidance | Structural — a namespace a client doesn't own can't collide with one it does, by construction | None built in — if two ecosystems both want to stash data in `metadata`, nothing stops key collisions; the *real* collision-avoidance strategy is Claude Code's top-level ignore-unknown-fields policy (§2 above), which routes around the problem instead of solving it the way AP does |
| File-based extension | Extension **directory** at plugin root named after the namespace, contents entirely client-defined | No equivalent single mechanism — Claude Code's many top-level directories (`agents/`, `hooks/`, `.lsp.json`, `themes/`, `monitors/`, `bin/`, ...) are effectively Claude Code's own always-present "extension directory," just not opt-in-namespaced since Claude Code doesn't anticipate sharing its manifest format with a same-named sibling client the way AP's design assumes multiple AP-conformant clients might coexist |

**Verdict: same problem, different solution shape.** AP assumes a future where *many* AP-conformant clients coexist and need to avoid stepping on each other's manifest data — hence reverse-domain namespacing as a hard requirement. Claude Code's manifest was designed assuming it's usually the *only* AI-agent client reading that particular file (even though it tolerates *non*-agent tools like VS Code or npm sharing the same file) — hence "ignore what you don't recognize" instead of "declare a namespace so nobody has to guess."

## 8. The marketplace layer (Anthropic-only)

Everything below exists in `marketplace.json` and has **no counterpart anywhere in Agent Plugins v1** — not a gap in the mapping, a gap in AP's scope:

| Claude Code marketplace concept | AP v1 equivalent |
|---|---|
| `marketplace.json` catalog file (`name`, `owner`, `plugins[]`, `description`, `metadata.pluginRoot`, `allowCrossMarketplaceDependenciesOn`, `renames`) | None — AP defines no catalog/registry format |
| Plugin **sources**: `github`, `url`, `git-subdir`, `npm`, `archive`, relative path | None — AP's client loads "from a directory path" (§11.1.1); fetching a plugin from anywhere is entirely out of scope |
| Install **scopes**: `user`, `project`, `local`, `managed` | None — AP has no install lifecycle at all, only "load" |
| Version resolution cascade (`plugin.json` → marketplace entry → git SHA → archive digest → `unknown`) | Partial overlap only in spirit — AP's `version` field exists for "update checks and cache freshness," but with no registry to resolve *against*, there's no cascade to define |
| `strict` mode (marketplace entry vs. `plugin.json` as component authority) | None — AP's `plugin.json` is unconditionally authoritative; there's no second document that could compete with it |
| `strictKnownMarketplaces` / managed marketplace allowlisting | None — AP defines no organizational policy layer |
| Release channels (two marketplaces, same plugin, different refs) | None |
| `renames` (plugin rename/removal migration) | None |
| Plugin cache (`~/.claude/plugins/cache`), path-traversal-via-copy enforcement, symlink dereferencing rules for same-marketplace file sharing | **Partial conceptual overlap only.** AP's §4.1 containment rules ("filesystem-resolved path MUST remain within the filesystem-resolved plugin root") address the *same underlying concern* — don't let a plugin reach files it shouldn't — but AP enforces it as a normative *validation rule* independent of any particular storage mechanism, whereas Claude Code enforces the *same outcome* as a side effect of literally copying plugins into a cache directory (paths outside plugin root "don't work" because they were never copied) plus a three-tier symlink policy (within-plugin preserved, same-marketplace dereferenced, outside-marketplace skipped) that has no AP analog since AP has no marketplace concept for "same-marketplace" to mean anything |

If you're building something that needs to interoperate with *both* specs, this is the layer to budget the most translation work for — it's not that the two specs disagree about marketplaces, it's that only one of them has an opinion at all.

## 9. Environment variables — naming and scope

| | Agent Plugins v1 (§9) | Claude Code |
|---|---|---|
| Root path variable | `PLUGIN_ROOT` | `CLAUDE_PLUGIN_ROOT` |
| Persistent data variable | `PLUGIN_DATA` | `CLAUDE_PLUGIN_DATA` |
| Extra variable | *(none)* | `CLAUDE_PROJECT_DIR` — third variable AP doesn't define, since AP's plugin model has no concept of "the project the plugin is currently operating in" the way Claude Code's session-oriented model does |
| Where they resolve to | Client-chosen; MUST create `PLUGIN_DATA` before subprocess launch, MUST be writable, MUST persist across updates, MAY delete on uninstall | `CLAUDE_PLUGIN_DATA` = `~/.claude/plugins/data/{sanitized-plugin-id}/`, created on first reference, **deleted by default** on uninstall from the last scope (opt out with `--keep-data`) |
| Expansion scope | Every string in `args`, every string value in `env`, and `cwd` — explicitly **not** in `env` *keys*, `command`, or fixed component locations | Field-by-field table varies **by component type**: skill/agent content (anywhere), hook/monitor commands (anywhere), MCP stdio (`command`, `args`, `env`), MCP remote (`url`, `headers`, `headersHelper`), LSP (`command`, `args`, `env`, `workspaceFolder`) — a much broader expansion surface than AP defines, and specifically includes `command`, which AP explicitly excludes |
| Reserved-name protection | An MCP server's `env` MUST NOT contain keys literally named `PLUGIN_ROOT`/`PLUGIN_DATA` — such an entry invalidates that server | Not documented as an explicit reject-on-collision rule for `CLAUDE_PLUGIN_ROOT`/`CLAUDE_PLUGIN_DATA` in the fetched reference |

## 10. Versioning and conformance

| | Agent Plugins v1 (§10–11) | Claude Code |
|---|---|---|
| Spec/schema versioning | `$schema` value is the single source of truth for which spec version (and therefore which validation rules) a package targets; schemas and spec text share one version number; clients MUST NOT fetch schemas at load time | No spec-version concept — Claude Code is versioned as a product (`v2.1.x` release numbers gate individual field support, e.g. `displayName` "Requires Claude Code v2.1.143 or later") rather than the manifest declaring a target spec version |
| Client conformance definition | Formal, numbered minimum-requirements list (§11.1) plus a non-normative checklist appendix — designed for **multiple independent implementations** to self-certify against | No formal conformance statement — Claude Code is the reference implementation of its own format, not one of several implementations checking itself against a shared external contract |
| Incremental adoption | Explicitly designed in: "a skills-only client can conform without supporting MCP servers" (§11.2) | Not applicable in the same sense — Claude Code supports its full component set as one product; the closest analogy is `strict: false` marketplaces choosing *which* of a plugin's components to expose, which is a curation decision, not a conformance tier |

---

## Summary table: does AP have an opinion here?

| Area | AP v1 covers it? | Claude Code implementation |
|---|---|---|
| Manifest format & location | ✅ (different path than Claude Code) | `.claude-plugin/plugin.json` |
| Skills discovery | ✅ (close match) | `skills/`, `commands/`, root `SKILL.md` |
| MCP server config | ✅ (stricter, narrower) | `.mcp.json` + inline + custom paths, `ws` transport, `headersHelper` |
| Agents/subagents | ❌ | `agents/` |
| Hooks | ❌ | `hooks/hooks.json`, 30+ events |
| LSP servers | ❌ | `.lsp.json` |
| Themes, monitors, workflows, channels | ❌ | All present, several `experimental` |
| Client/vendor extensibility | ✅ (namespaced `extensions`) | Unnamespaced `metadata` + ignore-unknown-fields |
| Plugin dependencies | ❌ | `dependencies` field, semver constraints |
| User-facing config prompts | ❌ | `userConfig` |
| Marketplace/catalog format | ❌ | `marketplace.json`, full spec unto itself |
| Plugin sourcing (git/npm/archive) | ❌ | 5 source types |
| Install scopes | ❌ | `user`/`project`/`local`/`managed` |
| Version resolution against a registry | ❌ | 5-tier cascade |
| Organizational policy (allow/deny marketplaces) | ❌ | `strictKnownMarketplaces`, managed settings |
