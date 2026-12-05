package install

import (
	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/config"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/state"
)

// StatusEntry reports the current state of one recorded install. Status is
// purely read-only: it never fetches sources, prompts, or writes anything.
type StatusEntry struct {
	SourceID      string              `json:"source_id"`
	Plugin        string              `json:"plugin"`
	Component     string              `json:"component"`
	ComponentType model.ComponentType `json:"component_type"`
	Agent         string              `json:"agent"`
	Mechanism     string              `json:"mechanism"`
	Target        string              `json:"target"`
	Version       string              `json:"version"`
	// State is one of "ok", "modified", or "missing".
	State string `json:"state"`
}

// Status reports the per-record install state by comparing each installed
// target's content hash against the hash recorded at install time (spec §10.3)
// and by confirming the target still exists. MCP records are checked by whether
// the agent's config file still contains the server entry (a whole-file hash
// would false-positive on unrelated edits).
func Status(st *state.Store, src *config.SourcesStore) ([]StatusEntry, error) {
	return StatusIn(agent.Scope{}, st, src)
}

// StatusIn is Status for an explicit scope. At project scope, reported targets
// are relative to the root, as they are stored.
func StatusIn(scope agent.Scope, st *state.Store, src *config.SourcesStore) ([]StatusEntry, error) {
	recs, err := loadRecords(st, scope)
	if err != nil {
		return nil, err
	}
	sources, err := src.Load()
	if err != nil {
		return nil, err
	}
	versionByPlugin := map[string]string{} // sourceID/plugin -> version
	for _, s := range sources {
		for _, p := range s.Plugins {
			versionByPlugin[s.ID+"/"+p.Name] = p.Version
		}
	}

	var out []StatusEntry
	for _, r := range recs {
		e := StatusEntry{
			SourceID:      r.SourceID,
			Plugin:        r.Plugin,
			Component:     r.Component,
			ComponentType: r.ComponentType,
			Agent:         r.Agent,
			Mechanism:     r.Mechanism,
			Target:        RelTarget(scope, r.Target),
			Version:       versionByPlugin[r.SourceID+"/"+r.Plugin],
		}
		e.State = recordState(r)
		out = append(out, e)
	}
	return out, nil
}

// recordState is "ok", "modified", or "missing" for one record (absolute
// paths).
func recordState(r *state.InstallRecord) string {
	switch r.ComponentType {
	case model.ComponentMCP:
		// Present if the agent config still declares the server key.
		if mcpEntryPresent(r) {
			return "ok"
		}
		return "missing"
	default:
		// pathExists uses Lstat, so a dangling symlink (its source dir gone
		// from the cache) would count as present and report ok while doctor
		// flags it broken. A link that resolves to nothing is missing as far
		// as the agent is concerned.
		if !pathExists(r.Target) || symlinkBroken(r.Target) {
			return "missing"
		}
		if r.Mechanism == string(agent.MechanismSymlink) {
			// A symlink target is owned by us; it is only "modified" if the
			// user detached it (replaced it with a real dir/file).
			if isSymlink(r.Target) {
				return "ok"
			}
			return "modified"
		}
		if !hashMatches(r.Hash, r.Target) {
			return "modified"
		}
		return "ok"
	}
}

// mcpEntryPresent reports whether the record's agent config still declares
// its MCP server under the agent's root key. It is a real key lookup, not a
// text search: doctor turns a false answer into a finding and exit 5, and a
// server's name routinely survives elsewhere in the file (per-project
// mcpServers maps in ~/.claude.json, URLs, paths) after its own key is gone.
func mcpEntryPresent(r *state.InstallRecord) bool {
	a, err := agent.ByID(agent.ID(r.Agent))
	if err != nil {
		return false
	}
	return a.HasMCP(r.Target, r.Component)
}
