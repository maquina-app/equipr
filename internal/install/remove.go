package install

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/config"
	"github.com/maquina-app/equipr/internal/errcode"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/state"
)

// RemoveParams configures `equipr remove`: removing a source from the registry.
type RemoveParams struct {
	Home     string
	State    *state.Store
	Sources  *config.SourcesStore
	SourceID string

	// Purge additionally drops every install record for the source, removes the
	// installed target files (and MCP config keys), and deletes the fetched
	// cache dir. Without it, install records are left in place (orphaned) for
	// `equipr doctor` to flag (spec §13).
	Purge bool
}

// RemoveResult reports what `equipr remove` did.
type RemoveResult struct {
	RemovedSource  *model.Source
	DroppedRecords []*state.InstallRecord
}

// RemoveSource removes a source from the sources registry. Under the lock, it
// drops the registry entry and, when purge is set, the source's records,
// installed targets, and cached clone.
func RemoveSource(p RemoveParams) (*RemoveResult, error) {
	scope := agent.User(p.Home)
	lock, err := p.State.Lock()
	if err != nil {
		return nil, err
	}
	defer lock.Unlock()

	list, err := p.Sources.Load()
	if err != nil {
		return nil, err
	}
	var kept []*model.Source
	var removed *model.Source
	for _, s := range list {
		if s.ID == p.SourceID {
			removed = s
		} else {
			kept = append(kept, s)
		}
	}
	if removed == nil {
		return nil, fmt.Errorf("%w: source %q", errcode.ErrNotFound, p.SourceID)
	}

	res := &RemoveResult{RemovedSource: removed}

	if p.Purge {
		recs, err := p.State.Load()
		if err != nil {
			return nil, err
		}
		var keptRecs []*state.InstallRecord
		for _, r := range recs {
			if r.SourceID != p.SourceID {
				keptRecs = append(keptRecs, r)
				continue
			}
			if err := removeInstalled(scope, r); err != nil {
				return nil, fmt.Errorf("remove installed %s/%s@%s: %w", r.Plugin, r.Component, r.Agent, err)
			}
			res.DroppedRecords = append(res.DroppedRecords, r)
		}
		if err := p.State.Save(keptRecs); err != nil {
			return nil, err
		}
		for _, dir := range cacheEntries(removed) {
			if err := os.RemoveAll(dir); err != nil {
				return nil, fmt.Errorf("remove cache dir %s: %w", dir, err)
			}
		}
	}

	if err := p.Sources.Save(kept); err != nil {
		return nil, err
	}
	return res, nil
}

// UninstallParams configures `equipr uninstall`: removing an installed plugin
// (or a single component) from the agents' files and the install manifest.
type UninstallParams struct {
	Home string
	// Scope selects the manifest and surfaces to uninstall from; unset means
	// the user scope rooted at Home.
	Scope    agent.Scope
	State    *state.Store
	SourceID string
	Plugin   string
	// Component, when non-empty, limits removal to one component of the plugin.
	Component string
}

// UninstallResult reports what `equipr uninstall` removed.
type UninstallResult struct {
	Removed []*state.InstallRecord
	// Remaining is the manifest left after the uninstall (absolute paths).
	Remaining []*state.InstallRecord
}

// Uninstall removes the installed target(s) for a plugin (or one component) and
// drops their records. It operates purely from the install manifest, so it
// works even if the source was already removed. If nothing matches it errors.
func Uninstall(p UninstallParams) (*UninstallResult, error) {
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
	var kept, removed []*state.InstallRecord
	for _, r := range recs {
		if r.SourceID == p.SourceID && r.Plugin == p.Plugin {
			if p.Component != "" && r.Component != p.Component {
				kept = append(kept, r)
				continue
			}
			if err := removeInstalled(scope, r); err != nil {
				return nil, fmt.Errorf("remove installed %s/%s@%s: %w", r.Plugin, r.Component, r.Agent, err)
			}
			removed = append(removed, r)
			continue
		}
		kept = append(kept, r)
	}
	if len(removed) == 0 {
		return nil, fmt.Errorf("%w: %s/%s is not installed", errcode.ErrNotFound, p.SourceID, p.Plugin)
	}
	if err := saveRecords(p.State, scope, kept); err != nil {
		return nil, err
	}
	return &UninstallResult{Removed: removed, Remaining: kept}, nil
}

// removeInstalled tears down one recorded install: an MCP server key is removed
// from the agent's config via the surgical editor; a skill/command target
// (file, dir, or symlink) is removed in place. A missing target is a no-op.
func removeInstalled(scope agent.Scope, rec *state.InstallRecord) error {
	if rec.ComponentType == model.ComponentMCP {
		a, err := agent.ByID(agent.ID(rec.Agent))
		if err != nil {
			return nil // unknown agent; nothing to remove from config
		}
		return a.RemoveMCP(scope, rec.Component)
	}
	if rec.Target == "" {
		return nil
	}
	if _, err := os.Lstat(rec.Target); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	if err := os.RemoveAll(rec.Target); err != nil {
		return err
	}
	// A command is installed as <name>/SKILL.md, so removing the file leaves an
	// empty <name>/ behind that agents would surface as a broken skill. Drop it
	// when it is empty; os.Remove refuses a non-empty dir, which is what we want.
	if rec.ComponentType == model.ComponentCommand {
		os.Remove(filepath.Dir(rec.Target))
	}
	return nil
}

// cacheEntries lists every cache directory that belongs to a source: its
// LocalDir, plus — beside it in the cache — the unpinned tree <id> and every
// pinned tree <id>@<sha>, which accumulate as a pin moves or is changed. Only
// siblings named for this source's ID are matched, so a LocalDir outside the
// cache (a test fixture, a hand-edited registry) never widens the deletion.
func cacheEntries(src *model.Source) []string {
	if src.LocalDir == "" {
		return nil
	}
	out := []string{src.LocalDir}
	dir := filepath.Dir(src.LocalDir)
	base := filepath.Base(src.LocalDir)
	if base != src.ID && !strings.HasPrefix(base, src.ID+"@") {
		return out
	}
	if p := filepath.Join(dir, src.ID); p != src.LocalDir {
		out = append(out, p)
	}
	pinned, _ := filepath.Glob(filepath.Join(dir, globEscape(src.ID)+"@*"))
	for _, p := range pinned {
		if p != src.LocalDir {
			out = append(out, p)
		}
	}
	return out
}

func globEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`)
	return r.Replace(s)
}
