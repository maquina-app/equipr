// Package source detects and parses plugin sources (spec §6): Claude Code
// marketplaces (root .claude-plugin/marketplace.json) and Agent Plugins v1
// packages (root plugin.json).
package source

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/version"
)

var idInvalid = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

// IDFromOrigin derives a stable source ID from an origin (URL or path).
// It uses the final path segment (repo/dir name) and strips git suffixes and
// any unsafe characters.
func IDFromOrigin(origin string) string {
	origin = strings.TrimSpace(origin)
	origin = strings.TrimSuffix(origin, "/")
	// handle scp-style git@host:owner/repo
	if i := strings.LastIndex(origin, ":"); i > 0 && strings.Contains(origin[:i], "@") {
		origin = origin[i+1:]
	}
	if i := strings.LastIndex(origin, "/"); i >= 0 {
		origin = origin[i+1:]
	}
	origin = strings.TrimSuffix(origin, ".git")
	// Strip common archive extensions so IDs stay clean (e.g. pkg-1.0.0.zip).
	for _, ext := range []string{".zip", ".tar.gz", ".tgz"} {
		origin = strings.TrimSuffix(origin, ext)
	}
	origin = idInvalid.ReplaceAllString(origin, "-")
	return strings.Trim(origin, "-.")
}

// marketplaceJSON is the subset of the Claude Code marketplace schema equipr
// reads (§8). A plugin's "source" is deliberately a RawMessage: the schema
// allows both a relative path string and an object form (github, git-subdir,
// npm, archive). Typing it as a string makes one object entry fail the whole
// document, taking every usable sibling plugin down with it.
type marketplaceJSON struct {
	Name    string `json:"name"`
	Plugins []struct {
		Name        string          `json:"name"`
		Source      json.RawMessage `json:"source"`
		Version     string          `json:"version"`
		Description string          `json:"description"`
		Author      struct {
			Name string `json:"name"`
		} `json:"author"`
	} `json:"plugins"`
}

// marketplaceSubdir resolves a marketplace entry's "source" to a directory
// inside the fetched source tree. It handles the relative-path string form and
// the object forms that carry an in-tree path; ok is false for a source equipr
// cannot resolve locally (a remote github/npm/archive reference), which the
// caller records as unsupported rather than treating as a parse failure.
func marketplaceSubdir(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		if str == "" {
			return "", false
		}
		return normalizeSubdir(str)
	}
	var obj struct {
		Source string `json:"source"`
		Path   string `json:"path"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return "", false
	}
	// git-subdir and relative-path object forms carry an in-tree path.
	if obj.Path != "" && !strings.Contains(obj.Path, "://") {
		return normalizeSubdir(obj.Path)
	}
	if obj.Source != "" && strings.HasPrefix(obj.Source, "./") {
		return normalizeSubdir(obj.Source)
	}
	return "", false
}

// normalizeSubdir trims a marketplace path to a clean relative subdirectory.
// ok is false only for a path that would escape the source tree; an empty
// subdir with ok=true means the source root ("./" or "."), which is how a
// single-plugin marketplace addresses the repository it lives in. The two must
// stay distinguishable: conflating "root" with "unresolvable" made every such
// marketplace report zero plugins.
func normalizeSubdir(p string) (string, bool) {
	p = strings.TrimPrefix(strings.TrimSpace(p), "./")
	p = filepath.Clean(p)
	if filepath.IsAbs(p) || p == ".." || strings.HasPrefix(p, ".."+string(filepath.Separator)) {
		return "", false
	}
	if p == "." {
		return "", true
	}
	return p, true
}

// pluginJSON is the shared manifest shape read from either a Claude Code
// plugin (.claude-plugin/plugin.json) or an AP package (root plugin.json).
type pluginJSON struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Author      struct {
		Name string `json:"name"`
	} `json:"author"`
	Repository string `json:"repository"`
}

// Detect determines the source type from a local directory by probing for the
// distinguishing manifest files.
func Detect(dir string) (model.SourceType, error) {
	if fileExists(filepath.Join(dir, ".claude-plugin", "marketplace.json")) {
		return model.SourceTypeMarketplace, nil
	}
	if fileExists(filepath.Join(dir, "plugin.json")) {
		return model.SourceTypePlugin, nil
	}
	return "", fmt.Errorf("cannot detect source type for %q: no .claude-plugin/marketplace.json and no plugin.json found", dir)
}

// DetectOrigin classifies an add-origin (spec §6.2 / §8) as git, npm, or
// archive so `equipr add` and `update` know how to fetch it. Detection is a
// best-effort heuristic, documented in README:
//   - explicit npm:    prefix, archive: by URL extension
//   - git remote URL:  has ://, git@ prefix, or .git suffix
//   - existing path:   git if it's a git repo or a local AP dir; npm (packed via
//     npm) if it's a package dir (package.json, no .git)
//   - anything else:   an npm package name (@scope/pkg, pkg, pkg@version)
func DetectOrigin(origin string) model.OriginKind {
	o := strings.TrimSpace(origin)
	if strings.HasPrefix(o, "npm:") {
		return model.OriginNPM
	}
	lower := strings.ToLower(o)
	if strings.HasSuffix(lower, ".zip") || strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") {
		return model.OriginArchive
	}
	if strings.Contains(o, "://") || strings.HasPrefix(o, "git@") || strings.HasSuffix(lower, ".git") {
		return model.OriginGit
	}
	if fi, err := os.Stat(o); err == nil {
		// A local package dir (package.json, not a git repo) is packed via npm.
		if fi.IsDir() && !hasPath(o, ".git") && hasPath(o, "package.json") {
			return model.OriginNPM
		}
		return model.OriginGit
	}
	return model.OriginNPM
}

// hasPath reports whether sub exists beneath dir.
func hasPath(dir, sub string) bool {
	_, err := os.Stat(filepath.Join(dir, sub))
	return err == nil
}

// Load parses a fetched source tree into a model.Source. dir is the root of the
// fetched tree; o.Subpath, when set, names the directory inside it that actually
// holds the plugin, so a repository of several independent Agent Plugins
// packages can be added one package at a time. id is carried through verbatim
// and gitSHA is a fallback version candidate.
//
// Kind is classified from o.Base, not o.Raw: a subpath must not change how the
// origin is fetched (".../pkg.zip#sub" is still an archive).
func Load(dir string, o Origin, id, gitSHA string) (*model.Source, error) {
	root := EffectiveRoot(dir, o.Subpath)
	typ, err := Detect(root)
	if err != nil {
		return nil, err
	}

	src := &model.Source{
		ID:       id,
		Type:     typ,
		Origin:   o.Raw,
		Kind:     DetectOrigin(o.Base),
		LocalDir: dir,
		Subpath:  o.Subpath,
	}

	switch typ {
	case model.SourceTypeMarketplace:
		plugins, unsupported, err := parseMarketplace(root, o.Subpath, id, gitSHA)
		if err != nil {
			return nil, err
		}
		src.Plugins = plugins
		src.UnsupportedPlugins = unsupported
	case model.SourceTypePlugin:
		plugin, err := parseAPPlugin(root, o.Subpath, id, gitSHA)
		if err != nil {
			return nil, err
		}
		src.Plugins = []*model.Plugin{plugin}
	default:
		return nil, fmt.Errorf("unsupported source type %q", typ)
	}
	return src, nil
}

func parseMarketplace(dir, subpath, id, gitSHA string) (plugins []*model.Plugin, unsupported []string, err error) {
	raw, err := os.ReadFile(filepath.Join(dir, ".claude-plugin", "marketplace.json"))
	if err != nil {
		return nil, nil, fmt.Errorf("read marketplace.json: %w", err)
	}
	var mf marketplaceJSON
	if err := json.Unmarshal(raw, &mf); err != nil {
		return nil, nil, fmt.Errorf("parse marketplace.json: %w", err)
	}

	for _, entry := range mf.Plugins {
		sub, ok := marketplaceSubdir(entry.Source)
		if !ok {
			// A source equipr cannot resolve inside the fetched tree (a remote
			// github/npm/archive reference, or a path escaping the tree). Skip
			// this plugin and keep the rest of the marketplace usable.
			unsupported = append(unsupported, entry.Name)
			continue
		}
		pluginDir := filepath.Join(dir, sub)
		pj, ok := readPluginManifest(filepath.Join(pluginDir, ".claude-plugin", "plugin.json"))
		if !ok {
			// Manifest is optional in Claude Code; fall back to the marketplace
			// entry's metadata.
			pj = &pluginJSON{
				Name:        entry.Name,
				Version:     entry.Version,
				Description: entry.Description,
			}
		}
		p := &model.Plugin{
			SourceID:    id,
			Name:        pj.Name,
			Version:     version.Resolve(pj.Version, entry.Version, gitSHA),
			Description: pj.Description,
			SourceDir:   joinSubdir(subpath, sub),
			Author:      pj.Author.Name,
			Repository:  pj.Repository,
		}
		discoverComponents(p, pluginDir)
		plugins = append(plugins, p)
	}
	return plugins, unsupported, nil
}

func parseAPPlugin(dir, subpath, id, gitSHA string) (*model.Plugin, error) {
	pj, ok := readPluginManifest(filepath.Join(dir, "plugin.json"))
	if !ok {
		return nil, fmt.Errorf("parse AP plugin: no plugin.json at root of %q", dir)
	}
	p := &model.Plugin{
		SourceID:    id,
		Name:        pj.Name,
		Version:     version.Resolve(pj.Version, "", gitSHA),
		Description: pj.Description,
		SourceDir:   joinSubdir(subpath, ""),
		Author:      pj.Author.Name,
		Repository:  pj.Repository,
	}
	discoverComponents(p, dir)
	return p, nil
}

// discoverComponents scans a plugin directory for skills/, commands/, and mcp
// components, populating the Plugin in place.
func discoverComponents(p *model.Plugin, dir string) {
	skillsDir := filepath.Join(dir, "skills")
	if entries, err := os.ReadDir(skillsDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if fileExists(filepath.Join(skillsDir, e.Name(), "SKILL.md")) {
				p.Skills = append(p.Skills, model.Component{
					Type: model.ComponentSkill,
					Name: e.Name(),
					Path: filepath.Join("skills", e.Name()),
				})
			}
		}
	}

	commandsDir := filepath.Join(dir, "commands")
	if entries, err := os.ReadDir(commandsDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if strings.HasSuffix(e.Name(), ".md") {
				name := strings.TrimSuffix(e.Name(), ".md")
				p.Commands = append(p.Commands, model.Component{
					Type: model.ComponentCommand,
					Name: name,
					Path: filepath.Join("commands", e.Name()),
				})
			}
		}
	}

	if entries := parseMCPServers(filepath.Join(dir, "mcp.json")); len(entries) > 0 {
		p.MCPServers = entries
	}

	// Sort for deterministic output.
	sort.Slice(p.Skills, func(i, j int) bool { return p.Skills[i].Name < p.Skills[j].Name })
	sort.Slice(p.Commands, func(i, j int) bool { return p.Commands[i].Name < p.Commands[j].Name })
}

func readPluginManifest(path string) (*pluginJSON, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var pj pluginJSON
	if err := json.Unmarshal(raw, &pj); err != nil {
		return nil, false
	}
	return &pj, true
}

// TreeDigest returns a sha256 over every file under dir (excluding the .git
// dir, which changes on every pull), in deterministic order. It is used to
// record a source's content digest at add/update time so `doctor` can detect a
// tampered or regenerated cache. A missing dir yields "".
func TreeDigest(dir string) string {
	h := sha256.New()
	var files []string
	err := filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(dir, p)
		if rerr != nil {
			return rerr
		}
		if fi.IsDir() {
			// skip the .git dir entirely
			if rel == ".git" || strings.HasPrefix(rel, ".git"+string(filepath.Separator)) {
				return filepath.SkipDir
			}
			return nil
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		return ""
	}
	sort.Strings(files)
	for _, rel := range files {
		io.WriteString(h, rel)
		h.Write([]byte{0})
		if raw, err := os.ReadFile(filepath.Join(dir, rel)); err == nil {
			h.Write(raw)
		}
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// EffectiveRoot is the directory that actually holds the plugin content: the
// fetched tree, offset by the origin's subpath when one was given.
func EffectiveRoot(dir, subpath string) string {
	if subpath == "" {
		return dir
	}
	return filepath.Join(dir, subpath)
}

// joinSubdir composes a path relative to the source's LocalDir from the
// origin's subpath and a path relative to the effective root. Install resolves
// components as LocalDir/SourceDir/Component.Path, so SourceDir must stay
// anchored at LocalDir even when the plugin lives further down the tree.
func joinSubdir(subpath, sub string) string {
	switch {
	case subpath == "" && sub == "":
		return "."
	case subpath == "":
		return sub
	case sub == "":
		return subpath
	}
	return filepath.Join(subpath, sub)
}
