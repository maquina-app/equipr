// Package install orchestrates installing components into target agents,
// writing install records under the equipr state lock.
//
// This file implements Phase 4: update propagation (§11) and status reporting.
//
// The six update steps (from the build brief §11; the exact ordering is a
// reasonable reconstruction — the authoritative equipr-spec.md is not present,
// so this is flagged in AGENTS.md):
//
//  1. Acquire the equipr state lock (§4, guards installs.json + config writes).
//  2. Load install records and the sources registry.
//  3. Lazy re-fetch: for every source that actually has install records, pull
//     fresh content (marketplace sources via git pull; AP local dirs are
//     re-scanned, or git-pulled when they are git repos). Sources with no
//     recorded installs are NOT fetched.
//  4. Reload source metadata; per record, run the §10.3 local-modification
//     conflict check (compare the installed target's content hash to the
//     hash recorded at install time).
//  5. Auto re-apply every recorded component to its agent using fresh content
//     (no separate apply step — confirmed for this spec). Locally-modified
//     targets follow the --on-conflict policy (prompt / overwrite / skip / fail)
//     instead of being silently overwritten.
//  6. Persist updated installs.json (fresh hashes) and sources.json (fresh
//     versions), unless --dry-run.
package install

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/config"
	"github.com/maquina-app/equipr/internal/fetchr"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/source"
	"github.com/maquina-app/equipr/internal/state"
)

// ConflictPolicy is how `equipr update` handles a locally-modified installed
// target (spec §10.3 --on-conflict).
type ConflictPolicy string

const (
	// ConflictPrompt asks the user whether to overwrite the local change.
	ConflictPrompt ConflictPolicy = "prompt"
	// ConflictOverwrite silently overwrites the local change.
	ConflictOverwrite ConflictPolicy = "overwrite"
	// ConflictSkip leaves the locally-modified target and its record untouched.
	ConflictSkip ConflictPolicy = "skip"
	// ConflictFail aborts the whole update on the first conflict.
	ConflictFail ConflictPolicy = "fail"
)

// ChangeKind classifies what happened to one recorded component during update.
type ChangeKind string

const (
	// ChangeUpToDate means content did not change and no re-apply was needed.
	ChangeUpToDate ChangeKind = "up-to-date"
	// ChangeApplied means fresh content was re-applied.
	ChangeApplied ChangeKind = "applied"
	// ChangeConflict means a locally-modified target was overwritten.
	ChangeConflict ChangeKind = "conflict"
	// ChangeConflictSkipped means a locally-modified target was left alone.
	ChangeConflictSkipped ChangeKind = "conflict-skipped"
	// ChangeObsolete means the component no longer exists upstream; its record
	// was dropped (installed files are left in place for `uninstall`/`doctor`).
	ChangeObsolete ChangeKind = "obsolete"
	// ChangeDryRun means the update is in --dry-run mode; nothing was written.
	ChangeDryRun ChangeKind = "would-update"
)

// Change describes one recorded component's outcome during update.
type Change struct {
	SourceID   string     `json:"source_id"`
	Plugin     string     `json:"plugin"`
	Component  string     `json:"component"`
	Agent      string     `json:"agent"`
	Kind       ChangeKind `json:"kind"`
	OldVersion string     `json:"old_version"`
	NewVersion string     `json:"new_version"`
}

// UpdateParams configures an update run.
type UpdateParams struct {
	Home string
	// Scope selects which records are updated: the user manifest (unset or
	// ScopeUser) or one project root's.
	Scope   agent.Scope
	State   *state.Store
	Sources *config.SourcesStore
	DryRun  bool
	Policy  ConflictPolicy
	// ConfirmConflict decides whether to overwrite a locally-modified target
	// under ConflictPrompt. It returns true to overwrite. May be nil; when nil
	// and Policy is prompt, conflicts resolve to skip (safe default for tests).
	ConfirmConflict func(rec *state.InstallRecord) (bool, error)
}

// UpdateResult reports what an update run did.
type UpdateResult struct {
	Changes []Change
}

// Update runs the six update steps (spec §11). Under DryRun it performs the
// lazy source re-fetch and detects changes/conflicts but writes nothing to
// installs.json, sources.json, agent skills, or agent config files.
func Update(p UpdateParams) (*UpdateResult, error) {
	scope := resolveScope(p.Home, p.Scope)
	lock, err := p.State.Lock()
	if err != nil {
		return nil, err
	}
	defer lock.Unlock()

	recs, err := loadRecords(p.State, scope)
	if err != nil {
		return nil, err
	}
	sources, err := p.Sources.Load()
	if err != nil {
		return nil, err
	}

	// step 3 — lazy re-fetch only sources that have install records.
	sourcesByID := map[string]*model.Source{}
	for _, s := range sources {
		sourcesByID[s.ID] = s
	}
	needed := map[string]bool{}
	for _, r := range recs {
		needed[r.SourceID] = true
	}

	fresh := map[string]*model.Source{} // reloaded source per fetched ID
	refreshed := map[string]bool{}
	for id := range needed {
		s, ok := sourcesByID[id]
		if !ok {
			continue // orphaned record; source no longer registered (doctor flags)
		}
		sha, err := refetchSource(s)
		if err != nil {
			// Cannot fetch fresh content; fall back to re-scanning the local
			// dir as-is so already-present records can still be reconciled.
			sha = ""
		}
		// The subpath was resolved at add time and recorded; re-resolving it from
		// the origin here would re-run ref detection against a tree that may have
		// moved on. Re-parse only to recover the fetchable base, then carry the
		// recorded subpath forward verbatim.
		o := originOf(s)
		reloaded, err := source.Load(s.LocalDir, o, s.ID, sha)
		if err != nil {
			return nil, fmt.Errorf("reload source %q after fetch: %w", s.ID, err)
		}
		reloaded.Digest = source.TreeDigest(source.EffectiveRoot(reloaded.LocalDir, reloaded.Subpath))
		fresh[id] = reloaded
		refreshed[id] = true
	}

	// step 4 + 5 — conflict check and re-apply per record.
	updated := make([]*state.InstallRecord, 0, len(recs))
	result := &UpdateResult{}
	for _, rec := range recs {
		freshSrc := fresh[rec.SourceID]
		var freshPlugin *model.Plugin
		var oldVersion string
		if s, ok := sourcesByID[rec.SourceID]; ok {
			if p := findPluginOrNil(s, rec.Plugin); p != nil {
				oldVersion = p.Version
			}
		}
		if freshSrc != nil {
			freshPlugin = findPluginOrNil(freshSrc, rec.Plugin)
		}

		change := Change{
			SourceID:   rec.SourceID,
			Plugin:     rec.Plugin,
			Component:  rec.Component,
			Agent:      rec.Agent,
			OldVersion: oldVersion,
		}
		if freshPlugin != nil {
			change.NewVersion = freshPlugin.Version
		}

		if freshSrc == nil || freshPlugin == nil {
			// Source or plugin is gone; can't re-apply. Keep the record so
			// doctor can flag it, but report it.
			change.Kind = ChangeUpToDate
			updated = append(updated, rec)
			result.Changes = append(result.Changes, change)
			continue
		}

		// MCP components are a targeted single-key merge; re-applying only
		// touches the key we own, so no local-modification conflict prompt is
		// needed (a full-file hash would false-positive on unrelated edits).
		if rec.ComponentType == model.ComponentMCP {
			if !mcpServerExists(freshPlugin, rec.Component) {
				change.Kind = ChangeObsolete
				result.Changes = append(result.Changes, change) // record dropped
				continue
			}
			if p.DryRun {
				change.Kind = ChangeDryRun
				result.Changes = append(result.Changes, change)
				updated = append(updated, rec)
				continue
			}
			inst, err := reapplyRecord(scope, rec, freshPlugin)
			if err != nil {
				return nil, fmt.Errorf("re-apply MCP %s/%s@%s: %w", rec.Plugin, rec.Component, rec.Agent, err)
			}
			rec.Target = inst.Target
			rec.SourcePath = inst.SourcePath
			rec.Mechanism = string(inst.Mechanism)
			rec.Hash = hashOf(inst.Target)
			change.Kind = ChangeApplied
			updated = append(updated, rec)
			result.Changes = append(result.Changes, change)
			continue
		}

		// skill / command
		if !pathExists(rec.SourcePath) {
			change.Kind = ChangeObsolete
			result.Changes = append(result.Changes, change) // record dropped
			continue
		}
		newHash := hashOf(rec.SourcePath)
		targetExists := pathExists(rec.Target)
		modified := localModified(rec)

		if targetExists && !modified && newHash == rec.Hash {
			change.Kind = ChangeUpToDate
			updated = append(updated, rec)
			result.Changes = append(result.Changes, change)
			continue
		}

		if modified && p.DryRun {
			// Report the conflict without prompting or writing.
			change.Kind = ChangeDryRun
			updated = append(updated, rec)
			result.Changes = append(result.Changes, change)
			continue
		}
		if modified {
			overwrite, err := resolveConflict(p, rec)
			if err != nil {
				return nil, err
			}
			if !overwrite {
				change.Kind = ChangeConflictSkipped
				updated = append(updated, rec)
				result.Changes = append(result.Changes, change)
				continue
			}
			change.Kind = ChangeConflict
		} else if p.DryRun {
			change.Kind = ChangeDryRun
			updated = append(updated, rec)
			result.Changes = append(result.Changes, change)
			continue
		} else {
			change.Kind = ChangeApplied
		}

		inst, err := reapplyRecord(scope, rec, nil)
		if err != nil {
			return nil, fmt.Errorf("re-apply %s/%s@%s: %w", rec.Plugin, rec.Component, rec.Agent, err)
		}
		rec.Target = inst.Target
		rec.SourcePath = inst.SourcePath
		rec.Mechanism = string(inst.Mechanism)
		rec.Hash = newHash
		updated = append(updated, rec)
		result.Changes = append(result.Changes, change)
	}

	// step 6 — persist (skip entirely under --dry-run).
	if !p.DryRun {
		if len(refreshed) > 0 && refreshedSourcesChanged(sources, fresh) {
			applyFresh(sources, fresh)
			if err := p.Sources.Save(sources); err != nil {
				return nil, err
			}
		}
		if err := saveRecords(p.State, scope, updated); err != nil {
			return nil, err
		}
	}

	return result, nil
}

// resolveConflict applies the --on-conflict policy to a locally-modified
// target, returning whether to overwrite it. It returns an error for
// ConflictFail (abort the whole update).
func resolveConflict(p UpdateParams, rec *state.InstallRecord) (bool, error) {
	label := fmt.Sprintf("%s/%s@%s (%s)", rec.Plugin, rec.Component, rec.Agent, rec.Target)
	return resolvePolicy(p.Policy, func() (bool, error) {
		if p.ConfirmConflict == nil {
			return false, nil // safe default for tests / non-interactive
		}
		return p.ConfirmConflict(rec)
	}, label)
}

// reapplyRecord re-installs one recorded component into its agent using fresh
// source content. freshPlugin is required for MCP components (to re-derive the
// entry); it is ignored for skill/command which re-install straight from the
// (already re-fetched) record.SourcePath.
func reapplyRecord(scope agent.Scope, rec *state.InstallRecord, freshPlugin *model.Plugin) (*agent.Installed, error) {
	a, err := agent.ByID(agent.ID(rec.Agent))
	if err != nil {
		return nil, err
	}
	// Copy so a recorded --mechanism override is honored without mutating the
	// package-level agent singleton.
	ac := *a
	if rec.Mechanism != "" {
		ac.Mechanism = agent.Mechanism(rec.Mechanism)
	}

	switch rec.ComponentType {
	case model.ComponentSkill:
		comp := model.Component{Type: rec.ComponentType, Name: rec.Component, Path: filepath.Base(rec.SourcePath)}
		return ac.InstallSkill(scope, filepath.Dir(rec.SourcePath), comp)
	case model.ComponentCommand:
		comp := model.Component{Type: rec.ComponentType, Name: rec.Component, Path: filepath.Base(rec.SourcePath)}
		return ac.InstallCommand(scope, filepath.Dir(rec.SourcePath), comp)
	case model.ComponentMCP:
		if freshPlugin == nil {
			return nil, fmt.Errorf("no fresh plugin metadata for MCP re-apply")
		}
		entry, ok := mcpByName(freshPlugin.MCPServers, rec.Component)
		if !ok {
			return nil, fmt.Errorf("MCP server %q no longer present in plugin %q", rec.Component, rec.Plugin)
		}
		return ac.InstallMCP(scope, entry)
	default:
		return nil, fmt.Errorf("unknown component type %q", rec.ComponentType)
	}
}

// refetchSource lazily refreshes one source. Marketplace sources are git-pulled
// (or cloned if the cache dir was removed). AP sources are re-scanned from
// their local dir; if that dir is itself a git repo it is pulled too. npm and
// archive sources are re-fetched from their origin. Returns the current git SHA
// ("" when none is available).
func refetchSource(src *model.Source) (string, error) {
	base := originOf(src).Base
	switch src.Kind {
	case model.OriginNPM:
		if err := fetchr.NpmPack(base, src.LocalDir); err != nil {
			return "", err
		}
		return "", nil
	case model.OriginArchive:
		return fetchr.ArchiveDownload(base, src.LocalDir)
	default: // git-backed sources (marketplace or AP repo/dir)
		switch src.Type {
		case model.SourceTypeMarketplace:
			if !pathExists(src.LocalDir) {
				return fetchr.GitClone(base, src.LocalDir)
			}
			return fetchr.GitPull(src.LocalDir)
		case model.SourceTypePlugin:
			if pathExists(src.LocalDir) && isGitRepo(src.LocalDir) {
				return fetchr.GitPull(src.LocalDir)
			}
			if pathExists(src.LocalDir) {
				if sha, err := fetchr.GitHeadSHA(src.LocalDir); err == nil {
					return sha, nil
				}
			}
			return "", nil
		default:
			return "", fmt.Errorf("unsupported source type %q", src.Type)
		}
	}
}

func isGitRepo(dir string) bool {
	return pathExists(filepath.Join(dir, ".git"))
}

// localModified reports whether a recorded install target was locally modified
// since it was installed (spec §10.3). It is mechanism-aware:
//   - copy: compare the installed target's content hash to the recorded hash.
//   - symlink: a symlink IS the source, so its content changes when the source
//     updates and can't signal a local edit; a local modification instead means
//     the user detached the symlink (replaced it with a real dir/file).
//
// A missing target is not a conflict (update restores it).
func localModified(rec *state.InstallRecord) bool {
	if !pathExists(rec.Target) {
		return false
	}
	if rec.Mechanism == string(agent.MechanismSymlink) {
		return !isSymlink(rec.Target)
	}
	return !hashMatches(rec.Hash, rec.Target)
}

func isSymlink(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeSymlink != 0
}

func pathExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func findPluginOrNil(s *model.Source, name string) *model.Plugin {
	for _, p := range s.Plugins {
		if p.Name == name {
			return p
		}
	}
	return nil
}

func mcpServerExists(p *model.Plugin, name string) bool {
	_, ok := mcpByName(p.MCPServers, name)
	return ok
}

// refreshedSourcesChanged reports whether any fetched source differs from the
// current registry (so we only write sources.json when something changed).
//
// The content digest is part of "differs". Upstream content very often changes
// without a version bump — an edited SKILL.md is the normal case — and if the
// refreshed digest is not persisted alongside it, `doctor` compares the new
// cache against a stale baseline and reports modified-cache forever.
func refreshedSourcesChanged(cur []*model.Source, fresh map[string]*model.Source) bool {
	byID := map[string]*model.Source{}
	for _, s := range cur {
		byID[s.ID] = s
	}
	for id, f := range fresh {
		old, ok := byID[id]
		if !ok {
			return true
		}
		if old.Digest != f.Digest {
			return true
		}
		if len(old.Plugins) != len(f.Plugins) {
			return true
		}
		for i, p := range old.Plugins {
			if i >= len(f.Plugins) {
				return true
			}
			if p.Name != f.Plugins[i].Name || p.Version != f.Plugins[i].Version {
				return true
			}
		}
	}
	return false
}

func applyFresh(cur []*model.Source, fresh map[string]*model.Source) {
	for i, s := range cur {
		if f, ok := fresh[s.ID]; ok {
			// A reloaded source is parsed from the tree and carries no
			// registration time; keep the one from the original add. Sources
			// written before AddedAt was stamped are backfilled here so they
			// stop serializing as the zero time.
			if !s.AddedAt.IsZero() {
				f.AddedAt = s.AddedAt
			} else if f.AddedAt.IsZero() {
				f.AddedAt = time.Now()
			}
			cur[i] = f
		}
	}
}

// originOf reconstructs the parsed origin for a recorded source: the fetchable
// base comes from re-parsing Source.Origin, while the subpath is the one
// resolved and stored at add time. A source recorded before subpaths existed
// simply has an empty Subpath and behaves exactly as before.
func originOf(src *model.Source) source.Origin {
	o, err := source.ParseOrigin(src.Origin)
	if err != nil {
		o = source.PlainOrigin(src.Origin)
	}
	o.TreeRest = ""
	o.Subpath = src.Subpath
	return o
}
