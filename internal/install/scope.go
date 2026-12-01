package install

import (
	"path/filepath"
	"strings"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/state"
)

// resolveScope returns s, or the user scope rooted at home when s is unset —
// so every caller that predates project scope keeps its 0.4.0 behavior.
func resolveScope(home string, s agent.Scope) agent.Scope {
	if s.Kind == "" {
		return agent.User(home)
	}
	return s
}

// loadRecords loads install records with every path absolute. At project scope
// targets are stored relative to the root (the root is a worktree that may be
// moved or recreated at another path), so they are anchored here, once, and the
// rest of the package only ever sees absolute paths.
func loadRecords(st *state.Store, s agent.Scope) ([]*state.InstallRecord, error) {
	recs, err := st.Load()
	if err != nil || !s.IsProject() {
		return recs, err
	}
	for _, r := range recs {
		r.Target = absUnder(s.Base, r.Target)
		r.SourcePath = absUnder(s.Base, r.SourcePath)
	}
	return recs, nil
}

// saveRecords persists records, writing project-scope paths relative to the
// root. It writes copies; the caller's records keep their absolute paths.
func saveRecords(st *state.Store, s agent.Scope, recs []*state.InstallRecord) error {
	if !s.IsProject() {
		return st.Save(recs)
	}
	out := make([]*state.InstallRecord, 0, len(recs))
	for _, r := range recs {
		c := *r
		c.Target = RelTarget(s, r.Target)
		c.SourcePath = RelTarget(s, r.SourcePath)
		out = append(out, &c)
	}
	return st.Save(out)
}

func absUnder(base, p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(base, filepath.FromSlash(p))
}

// RelTarget returns path relative to a project root (slash-separated) when it
// lies inside it; anything else — every user-scope path, and a cache path a
// project record points at — is returned unchanged.
func RelTarget(s agent.Scope, path string) string {
	if !s.IsProject() || path == "" {
		return path
	}
	rel, err := filepath.Rel(s.Base, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}
	return filepath.ToSlash(rel)
}
