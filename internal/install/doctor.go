package install

import (
	"fmt"
	"os"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/config"
	"github.com/maquina-app/equipr/internal/gitexclude"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/source"
	"github.com/maquina-app/equipr/internal/state"
)

// DoctorIssue describes one health problem found by `equipr doctor` (spec §13).
type DoctorIssue struct {
	// Kind is one of "orphaned-record", "vanished-config-dir", "broken-symlink".
	Kind string `json:"kind"`
	// Record is the install record the issue concerns (nil for none).
	Record *state.InstallRecord `json:"record,omitempty"`
	// Detail is a human-readable explanation.
	Detail string `json:"detail"`
}

// DoctorParams configures `equipr doctor`.
type DoctorParams struct {
	Home string
	// Scope selects the manifest to check; unset means the user scope.
	Scope   agent.Scope
	State   *state.Store
	Sources *config.SourcesStore
	// Repo is the git work tree holding a project root, or nil (user scope, or
	// a root outside git). It enables the not-excluded check.
	Repo *gitexclude.Repo
}

// Doctor scans every recorded install for the three §13 failure classes:
//
//  1. orphaned-record:    the record's source is no longer in sources.json
//     (e.g. `equipr remove` without --purge).
//  2. vanished-config-dir: the target agent's config dir no longer exists under
//     $HOME (the agent was removed/uninstalled after we installed into it).
//  3. broken-symlink:      a recorded symlink target resolves to a path that
//     no longer exists (the source moved / cache was cleaned).
//
// It is read-only: it never fetches, writes, or prompts.
func Doctor(p DoctorParams) ([]DoctorIssue, error) {
	scope := resolveScope(p.Home, p.Scope)
	if scope.IsProject() {
		return doctorProject(p, scope)
	}
	recs, err := p.State.Load()
	if err != nil {
		return nil, err
	}
	sources, err := p.Sources.Load()
	if err != nil {
		return nil, err
	}
	registered := map[string]bool{}
	for _, s := range sources {
		registered[s.ID] = true
	}

	var issues []DoctorIssue
	for _, r := range recs {
		if !registered[r.SourceID] {
			issues = append(issues, DoctorIssue{
				Kind:   "orphaned-record",
				Record: r,
				Detail: fmt.Sprintf("%s/%s (%s) has source %q which is no longer registered (equipr remove without --purge)",
					r.Plugin, r.Component, r.Agent, r.SourceID),
			})
		}

		a, err := agent.ByID(agent.ID(r.Agent))
		if err != nil {
			continue // unknown agent id in record; nothing more to check
		}
		cfgDir := a.ConfigDir(p.Home)
		if !dirExists(cfgDir) {
			issues = append(issues, DoctorIssue{
				Kind:   "vanished-config-dir",
				Record: r,
				Detail: fmt.Sprintf("%s/%s (%s) targets agent %s whose config dir %s no longer exists",
					r.Plugin, r.Component, r.Agent, r.Agent, cfgDir),
			})
		}

		if r.Mechanism == string(agent.MechanismSymlink) && isSymlink(r.Target) {
			if dest, err := os.Readlink(r.Target); err == nil && !pathExists(dest) {
				issues = append(issues, DoctorIssue{
					Kind:   "broken-symlink",
					Record: r,
					Detail: fmt.Sprintf("%s/%s (%s) symlink %s -> %s is broken",
						r.Plugin, r.Component, r.Agent, r.Target, dest),
				})
			}
		}

		// An MCP record's target is the agent config file itself, so the file
		// being present proves nothing: the user (or another tool) may have
		// removed the server key since the install. Only check while the
		// agent's config dir still exists — a vanished dir is already its own
		// finding above, and there is no second issue to stack on it.
		if r.ComponentType == model.ComponentMCP && dirExists(cfgDir) && !mcpEntryPresent(r.Target, r.Component) {
			issues = append(issues, DoctorIssue{
				Kind:   "missing-mcp",
				Record: r,
				Detail: fmt.Sprintf("%s/%s (%s) server %q is no longer present in agent config %s",
					r.Plugin, r.Component, r.Agent, r.Component, r.Target),
			})
		}
	}

	// modified-cache is an equipr extension beyond §13's three cases: a source's
	// on-disk cache dir no longer matches the content digest recorded at
	// add/update time (tampered, regenerated, or deleted). Sources added before
	// digests existed have no baseline and are skipped.
	for _, s := range sources {
		if s.Digest == "" {
			continue
		}
		// Digests are taken over the source's effective root — the fetched tree
		// offset by its subpath — so a subpath source is not reported modified
		// every time a sibling plugin in the same repository changes. Must match
		// how add/update compute it, or every subpath source is permanently
		// "modified" with no command able to clear it.
		root := source.EffectiveRoot(s.LocalDir, s.Subpath)
		if got := source.TreeDigest(root); got != s.Digest {
			issues = append(issues, DoctorIssue{
				Kind: "modified-cache",
				Detail: fmt.Sprintf("source %q cache dir %s no longer matches the recorded digest "+
					"(re-run `equipr add %s` or `equipr update` to refresh)", s.ID, root, s.Origin),
			})
		}
	}
	return issues, nil
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
