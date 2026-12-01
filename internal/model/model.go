// Package model defines the core domain types for equipr: sources, plugins,
// and their components. See CLAUDE.md for the spec.
package model

import "time"

// SourceType distinguishes the two origin formats equipr understands (spec §6).
type SourceType string

const (
	// SourceTypeMarketplace is a Claude Code marketplace: a repo whose root
	// holds .claude-plugin/marketplace.json, with plugins in subdirectories.
	SourceTypeMarketplace SourceType = "marketplace"
	// SourceTypePlugin is an Agent Plugins v1 package: a repo whose root holds
	// plugin.json (per the AP spec, §5.1: manifest at plugin root).
	SourceTypePlugin SourceType = "plugin"
)

// OriginKind distinguishes how a source is fetched (spec §8): by git, by `npm
// pack`, or by downloading an archive. It is independent of SourceType (the
// on-disk manifest format).
type OriginKind string

const (
	// OriginGit is a git repository (https/git URL, scp-style, or a local dir).
	OriginGit OriginKind = "git"
	// OriginNPM is an npm package spec (name, name@version, @scope/pkg), fetched
	// via `npm pack`.
	OriginNPM OriginKind = "npm"
	// OriginArchive is a zip/tar.gz archive URL, fetched over HTTP and extracted.
	OriginArchive OriginKind = "archive"
)

// Source is a single source of plugins added via `equipr add`.
type Source struct {
	ID      string     `json:"id"`             // stable identifier, derived from origin
	Type    SourceType `json:"type"`           // marketplace | plugin
	Origin  string     `json:"origin"`         // URL or filesystem path given to add
	Kind    OriginKind `json:"kind,omitempty"` // how the origin is fetched (git|npm|archive)
	Version string     `json:"version,omitempty"`
	// Digest is a sha256 over the fetched source tree (excluding .git), recorded
	// at add/update time so `equipr doctor` can detect a tampered / regenerated
	// cache. Empty for sources added before this field existed.
	Digest   string `json:"digest,omitempty"`
	LocalDir string `json:"local_dir"` // local directory the source was fetched to
	// Subpath is the directory within LocalDir that holds this source's plugin
	// content, set when the origin named one ("<url>#plugins/foo"). Empty when
	// the plugin is at the root of the fetched tree. It exists because the Agent
	// Plugins spec roots a plugin at a directory and defines no multi-plugin
	// index, so a repo of several packages is addressed one directory at a time.
	Subpath string `json:"subpath,omitempty"`
	// Ref is the git ref (tag, branch, or commit sha) the source is pinned to,
	// exactly as given to `add --ref`. Empty for an unpinned source, which
	// tracks the default branch.
	Ref string `json:"ref,omitempty"`
	// ResolvedSHA is the commit Ref resolved to when it was last fetched. A
	// pinned source's tree lives at cache/sources/<id>@<sha12>, so this also
	// names the cache entry LocalDir points at.
	ResolvedSHA string    `json:"resolved_sha,omitempty"`
	Plugins     []*Plugin `json:"plugins"`
	// UnsupportedPlugins names marketplace entries whose source form equipr
	// cannot resolve inside the fetched tree (remote github/npm/archive
	// references). They are skipped rather than failing the whole marketplace.
	UnsupportedPlugins []string  `json:"unsupported_plugins,omitempty"`
	AddedAt            time.Time `json:"added_at"`
}

// Plugin is one installable plugin within a Source.
type Plugin struct {
	SourceID    string `json:"source_id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description,omitempty"`
	// SourceDir is the subdirectory within the source's LocalDir that holds
	// this plugin's content. "." for an AP (single-plugin) source.
	SourceDir  string      `json:"source_dir"`
	Author     string      `json:"author,omitempty"`
	Repository string      `json:"repository,omitempty"`
	Skills     []Component `json:"skills,omitempty"`
	Commands   []Component `json:"commands,omitempty"`
	MCPServers []MCPEntry  `json:"mcp_servers,omitempty"`
}

// ComponentType enumerates the component kinds equipr can install.
type ComponentType string

const (
	ComponentSkill   ComponentType = "skill"
	ComponentCommand ComponentType = "command"
	ComponentMCP     ComponentType = "mcp"
)

// Component is a single skill or command within a Plugin.
type Component struct {
	Type ComponentType `json:"type"`
	Name string        `json:"name"`
	// Path is the filesystem path relative to the plugin's SourceDir:
	//   - skill:  the directory containing SKILL.md
	//   - command: the .md file, normalized at install time to <name>/SKILL.md
	Path string `json:"path"`
}

// MCPEntry is a single MCP server definition from a plugin's mcp.json.
type MCPEntry struct {
	Name    string            `json:"name"`
	Type    string            `json:"type,omitempty"` // "local"|"remote" (opencode); inferred elsewhere
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	URL     string            `json:"url,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}
