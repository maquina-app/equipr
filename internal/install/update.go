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
	"sort"
	"strings"
	"time"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/config"
	"github.com/maquina-app/equipr/internal/fetchr"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/source"
	"github.com/maquina-app/equipr/internal/state"
	"github.com/maquina-app/equipr/internal/version"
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
	// is KEPT so `uninstall` (manifest-driven) can still remove the installed
	// files, and every later update re-flags it until the user removes it.
	ChangeObsolete ChangeKind = "obsolete"
	// ChangeDryRun means the update is in --dry-run mode; nothing was written.
	ChangeDryRun ChangeKind = "would-update"
	// ChangeRefreshFailed means the source could not be reloaded after its
	// fetch (or the whole fetch failed and the tree is unusable). Its records
	// are kept unchanged — nothing is re-applied for it — and `doctor` still
	// checks the cache against the last good digest. Reported per record so
	// one broken source is visible without aborting the other sources' update.
	ChangeRefreshFailed ChangeKind = "refresh-failed"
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
	// Err carries the reason a change could not reflect fresh source content:
	// the source's refetch failed (change processed from the cached copy), or
	// its tree could not be reloaded (ChangeRefreshFailed). Empty in the
	// normal case.
	Err string `json:"error,omitempty"`
	// Conflict marks a change that involves a locally-modified target. Under
	// --dry-run the generic would-update kind would otherwise hide that the
	// run intends to overwrite a local edit — the single piece of information
	// the user most needs before deciding to proceed.
	Conflict bool `json:"conflict,omitempty"`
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
	// CacheDir enables per-source cache locking (exclusive while re-fetching,
	// shared while re-applying). Empty disables it.
	CacheDir string
	// LockSources, when set, guards the sources.json write. A project-scope
	// update holds only its root's lock, so it must take the global lock for
	// the registry write; a user-scope update already holds it (State is the
	// global store) and leaves this nil.
	LockSources func() (func(), error)
}

// UpdateResult reports what an update run did.
type UpdateResult struct {
	Changes []Change
	// Moved lists pinned refs (branches, or a re-pointed tag) that resolved to
	// a different commit than the one recorded.
	Moved []RefMove
}

// RefMove reports a pinned ref that now resolves to another commit.
type RefMove struct {
	SourceID string `json:"source_id"`
	Ref      string `json:"ref"`
	From     string `json:"from"`
	To       string `json:"to"`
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
	result := &UpdateResult{}
	broken := map[string]error{}      // id → why its tree could not be reloaded
	fetchFailed := map[string]error{} // id → why its refetch fell back to the cache
	for _, id := range sortedKeys(needed) {
		s, ok := sourcesByID[id]
		if !ok {
			continue // orphaned record; source no longer registered (doctor flags)
		}
		unlock, err := state.LockCache(p.CacheDir, id, false)
		if err != nil {
			return nil, err
		}
		sha, localDir, err := refetchSource(s)
		unlock()
		if err != nil {
			// Cannot fetch fresh content; fall back to re-scanning the local
			// dir as-is so already-present records can still be reconciled.
			// The failure is not silent: it is reported on every affected
			// change, so a stale tree is never presented as freshly updated.
			sha, localDir = s.ResolvedSHA, s.LocalDir
			fetchFailed[id] = err
		}
		if s.Ref != "" && sha != "" && sha != s.ResolvedSHA {
			result.Moved = append(result.Moved, RefMove{SourceID: id, Ref: s.Ref, From: s.ResolvedSHA, To: sha})
		}
		// The subpath was resolved at add time and recorded; re-resolving it from
		// the origin here would re-run ref detection against a tree that may have
		// moved on. Re-parse only to recover the fetchable base, then carry the
		// recorded subpath forward verbatim.
		o := originOf(s)
		reloaded, err := source.Load(localDir, o, s.ID, sha)
		if err != nil {
			// An unreadable source must not abort the update for every other
			// source: hold its records unchanged (reported below) and let the
			// rest of the run proceed. Its digest is not persisted, so `doctor`
			// still compares it against the last good baseline.
			broken[id] = fmt.Errorf("reload source %q after fetch: %w", s.ID, err)
			continue
		}
		if s.Ref != "" {
			reloaded.Ref, reloaded.ResolvedSHA = s.Ref, sha
		}
		if fetchFailed[id] != nil {
			carryVersions(reloaded, s)
		}
		reloaded.Digest = source.TreeDigest(source.EffectiveRoot(reloaded.LocalDir, reloaded.Subpath))
		fresh[id] = reloaded
		refreshed[id] = true
	}

	// Re-applying copies out of the cache: hold each source's cache lock shared
	// until the re-apply is done.
	// They are released before step 6, which may wait on the global lock.
	var unlocks []func()
	releaseCache := func() {
		for _, u := range unlocks {
			u()
		}
		unlocks = nil
	}
	defer releaseCache()
	for _, id := range sortedKeys(refreshed) {
		unlock, err := state.LockCache(p.CacheDir, id, true)
		if err != nil {
			return nil, err
		}
		unlocks = append(unlocks, unlock)
	}

	// step 4 + 5 — conflict check and re-apply per record.
	updated := make([]*state.InstallRecord, 0, len(recs))
	for _, rec := range recs {
		freshSrc := fresh[rec.SourceID]
		if freshSrc != nil {
			// A pinned source that moved now lives in another cache entry; point
			// the record at the same component there. A no-op when the entry
			// did not change (every unpinned source).
			rec.SourcePath = rebaseSourcePath(rec.SourceID, rec.SourcePath, freshSrc.LocalDir)
		}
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
		if ferr, had := fetchFailed[rec.SourceID]; had && ferr != nil {
			change.Err = fmt.Sprintf("fetch failed (processed from cached copy): %v", ferr)
		}

		if berr, held := broken[rec.SourceID]; held {
			// Source could not be reloaded: keep the record and its files as-is.
			change.Kind = ChangeRefreshFailed
			if berr != nil {
				change.Err = berr.Error()
			}
			updated = append(updated, rec)
			result.Changes = append(result.Changes, change)
			continue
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
				// Record kept, not dropped: see the skill/command branch below —
				// for MCP the stranded artifact includes the config key.
				updated = append(updated, rec)
				result.Changes = append(result.Changes, change)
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
			rec.ResolvedSHA = freshSrc.ResolvedSHA
			change.Kind = ChangeApplied
			updated = append(updated, rec)
			result.Changes = append(result.Changes, change)
			continue
		}

		// skill / command
		if !pathExists(rec.SourcePath) {
			change.Kind = ChangeObsolete
			// Record kept, not dropped: uninstall works purely from the
			// manifest, so dropping the record here stranded the installed
			// files with no command able to remove them — the source stays
			// registered, so doctor's orphaned-record check never fires
			// either. The record persists until an explicit `equipr
			// uninstall`, and every later update keeps flagging it.
			updated = append(updated, rec)
			result.Changes = append(result.Changes, change)
			continue
		}
		newHash := hashOf(rec.SourcePath)
		targetExists := pathExists(rec.Target)
		modified := localModified(rec)

		if targetExists && !modified && newHash == rec.Hash {
			change.Kind = ChangeUpToDate
			rec.ResolvedSHA = freshSrc.ResolvedSHA
			updated = append(updated, rec)
			result.Changes = append(result.Changes, change)
			continue
		}

		if modified && p.DryRun {
			// Report the conflict without prompting or writing.
			change.Kind = ChangeDryRun
			change.Conflict = true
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
		rec.ResolvedSHA = freshSrc.ResolvedSHA
		updated = append(updated, rec)
		result.Changes = append(result.Changes, change)
	}

	releaseCache()

	// step 6 — persist (skip entirely under --dry-run).
	if !p.DryRun {
		if len(refreshed) > 0 && refreshedSourcesChanged(sources, fresh) {
			if err := saveFreshSources(p, sources, fresh); err != nil {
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

// refetchSource lazily refreshes one source and returns its current commit
// ("" when none is available) and the directory its tree is now in.
//
// A pinned source re-resolves its ref with ls-remote and fetches only when the
// ref moved, into a new <id>@<sha> entry — so the tree any record was installed
// from is never rewritten. A sha pin (ls-remote finds no such name) cannot
// move; its entry is re-fetched only if it went missing.
//
// Unpinned sources behave as in 0.4.0: marketplace sources are git-pulled (or
// cloned if the cache dir was removed); AP sources are re-scanned from their
// local dir, git-pulled if it is a repo; npm and archive sources are re-fetched.
func refetchSource(src *model.Source) (sha, localDir string, err error) {
	base := originOf(src).Base
	if src.Ref != "" {
		return refetchPinned(src, base)
	}
	localDir = src.LocalDir
	switch src.Kind {
	case model.OriginNPM:
		if err := fetchr.NpmPack(base, src.LocalDir); err != nil {
			return "", localDir, err
		}
		return "", localDir, nil
	case model.OriginArchive:
		sha, err = fetchr.ArchiveDownload(base, src.LocalDir)
		return sha, localDir, err
	default: // git-backed sources (marketplace or AP repo/dir)
		switch src.Type {
		case model.SourceTypeMarketplace:
			if !pathExists(src.LocalDir) {
				sha, err = fetchr.GitClone(base, src.LocalDir)
				return sha, localDir, err
			}
			sha, err = fetchr.GitPull(src.LocalDir)
			return sha, localDir, err
		case model.SourceTypePlugin:
			if pathExists(src.LocalDir) && isGitRepo(src.LocalDir) {
				sha, err = fetchr.GitPull(src.LocalDir)
				return sha, localDir, err
			}
			if pathExists(src.LocalDir) {
				if sha, err := fetchr.GitHeadSHA(src.LocalDir); err == nil {
					return sha, localDir, nil
				}
			}
			return "", localDir, nil
		default:
			return "", localDir, fmt.Errorf("unsupported source type %q", src.Type)
		}
	}
}

func refetchPinned(src *model.Source, base string) (string, string, error) {
	sourcesDir := filepath.Dir(src.LocalDir)
	target := src.ResolvedSHA
	remote, err := fetchr.GitLsRemote(base, src.Ref)
	if err != nil {
		return "", "", err
	}
	if remote != "" {
		target = remote
	}
	if target == src.ResolvedSHA && pathExists(src.LocalDir) {
		return src.ResolvedSHA, src.LocalDir, nil
	}
	sha, dir, err := fetchr.FetchPinned(sourcesDir, src.ID, base, target)
	if err != nil {
		return "", "", err
	}
	return sha, dir, nil
}

// rebaseSourcePath re-anchors a record's source path in a source's current
// cache entry. Records hold an absolute path into the entry they were
// installed from (cache/sources/<id> or cache/sources/<id>@<sha>); when a pin
// moves, the same component now lives under a different entry. Paths outside
// an entry named for this source are returned unchanged.
func rebaseSourcePath(id, p, newLocalDir string) string {
	rel, err := filepath.Rel(filepath.Dir(newLocalDir), p)
	if err != nil {
		return p
	}
	parts := strings.SplitN(filepath.ToSlash(rel), "/", 2)
	if len(parts) != 2 || (parts[0] != id && !strings.HasPrefix(parts[0], id+"@")) {
		return p
	}
	return filepath.Join(newLocalDir, filepath.FromSlash(parts[1]))
}

// saveFreshSources writes refreshed sources into the registry. Under
// LockSources (project scope) it re-reads the registry inside the lock, since
// another equipr may have changed it since this update loaded it.
func saveFreshSources(p UpdateParams, sources []*model.Source, fresh map[string]*model.Source) error {
	if p.LockSources != nil {
		unlock, err := p.LockSources()
		if err != nil {
			return err
		}
		defer unlock()
		if sources, err = p.Sources.Load(); err != nil {
			return err
		}
	}
	applyFresh(sources, fresh)
	return p.Sources.Save(sources)
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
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

// symlinkBroken reports whether path is a symlink whose target does not
// resolve. It follows the link with os.Stat rather than checking the raw
// Readlink value, which for a relative link would be resolved against the
// process's cwd instead of the link's own directory.
func symlinkBroken(path string) bool {
	if !isSymlink(path) {
		return false
	}
	_, err := os.Stat(path)
	return err != nil
}

func pathExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// carryVersions restores the registered version of every plugin that a reload
// after a failed fetch could only resolve as unknown. Without the fetch there
// is no git SHA or archive digest to fall back on (§7), yet the cache is the
// same content those versions described — the fetchers leave it untouched on
// failure — so the registered version is still the true one. Persisting
// "unknown" instead would rewrite sources.json on every transient network
// failure and report a spurious version change on the next good update.
func carryVersions(reloaded, registered *model.Source) {
	for _, p := range reloaded.Plugins {
		if p.Version != version.Unknown {
			continue
		}
		if old := findPluginOrNil(registered, p.Name); old != nil && old.Version != "" {
			p.Version = old.Version
		}
	}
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
		if old.ResolvedSHA != f.ResolvedSHA || old.LocalDir != f.LocalDir {
			return true
		}
		// Plugins are compared as name→version sets, not positionally: the
		// index only reflects this run's sort order, so an upstream reorder —
		// the exact thing a marketplace or plugin list can do for free — must
		// not force a registry rewrite, and a rename must not hide behind
		// index alignment.
		oldSet := make(map[string]string, len(old.Plugins))
		for _, p := range old.Plugins {
			oldSet[p.Name] = p.Version
		}
		newSet := make(map[string]string, len(f.Plugins))
		for _, p := range f.Plugins {
			newSet[p.Name] = p.Version
		}
		if len(oldSet) != len(newSet) {
			return true
		}
		for name, v := range newSet {
			if old, ok := oldSet[name]; !ok || old != v {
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

// FetchBase is the part of a recorded source's origin that is fetched: the
// origin with any "#subpath" removed.
func FetchBase(src *model.Source) string { return originOf(src).Base }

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
