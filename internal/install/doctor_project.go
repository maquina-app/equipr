package install

import (
	"fmt"
	"path"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/state"
)

// doctorProject checks one project root's records:
//
//   - orphaned-record: the record's source is no longer registered;
//   - missing-target / modified-target: the installed files are gone or edited;
//   - sha-mismatch: a pinned record was installed from another commit than the
//     one its source is pinned at now (repinned, or a branch pin moved), or the
//     cache entry it was installed from is gone;
//   - not-excluded: inside a git work tree, an installed path (or .equipr/) is
//     not ignored, so it shows in `git status`.
//
// Agent config dirs under $HOME say nothing about a project install, so
// vanished-config-dir does not apply.
func doctorProject(p DoctorParams, scope agent.Scope) ([]DoctorIssue, error) {
	recs, err := loadRecords(p.State, scope)
	if err != nil {
		return nil, err
	}
	sources, err := p.Sources.Load()
	if err != nil {
		return nil, err
	}
	registered := map[string]*model.Source{}
	for _, s := range sources {
		registered[s.ID] = s
	}

	var issues []DoctorIssue
	for _, r := range recs {
		label := fmt.Sprintf("%s/%s (%s)", r.Plugin, r.Component, r.Agent)
		rel := RelTarget(scope, r.Target)
		src := registered[r.SourceID]
		if src == nil {
			issues = append(issues, DoctorIssue{Kind: "orphaned-record", Record: r,
				Detail: fmt.Sprintf("%s has source %q which is no longer registered", label, r.SourceID)})
		}
		switch recordState(r) {
		case "missing":
			issues = append(issues, DoctorIssue{Kind: "missing-target", Record: r,
				Detail: fmt.Sprintf("%s target %s no longer exists (re-run install or update)", label, rel)})
		case "modified":
			issues = append(issues, DoctorIssue{Kind: "modified-target", Record: r,
				Detail: fmt.Sprintf("%s target %s was modified after install", label, rel)})
		}
		if r.ResolvedSHA != "" && r.ComponentType != model.ComponentMCP {
			switch {
			case src != nil && src.ResolvedSHA != r.ResolvedSHA:
				now := src.ResolvedSHA
				if now == "" {
					now = "unpinned"
				}
				issues = append(issues, DoctorIssue{Kind: "sha-mismatch", Record: r,
					Detail: fmt.Sprintf("%s was installed from %s, but source %q is now at %s "+
						"(run `equipr update --scope project`)", label, r.ResolvedSHA, r.SourceID, now)})
			case !pathExists(r.SourcePath):
				issues = append(issues, DoctorIssue{Kind: "sha-mismatch", Record: r,
					Detail: fmt.Sprintf("%s was installed from %s, whose cache entry %s is gone",
						label, r.ResolvedSHA, r.SourcePath)})
			}
		}
		if p.Repo != nil {
			if pat := excludedPath(r, rel); pat != "" && !p.Repo.Ignored(pat) &&
				!(r.ComponentType == model.ComponentMCP && p.Repo.Tracked(rel)) {
				issues = append(issues, DoctorIssue{Kind: "not-excluded", Record: r,
					Detail: fmt.Sprintf("%s target %s is not git-ignored and will show in git status "+
						"(re-run install with --git-exclude)", label, pat)})
			}
		}
	}
	if p.Repo != nil && len(recs) > 0 && !p.Repo.Ignored(".equipr/installs.json") {
		issues = append(issues, DoctorIssue{Kind: "not-excluded",
			Detail: ".equipr/ is not git-ignored and will show in git status (re-run install with --git-exclude)"})
	}
	return issues, nil
}

// excludedPath is the path whose ignore status says whether a record is kept
// out of git: a file inside a skill dir, a command's SKILL.md, or the MCP
// config itself. git check-ignore needs a path, and a file inside the dir is
// what `git status` would otherwise list.
func excludedPath(r *state.InstallRecord, rel string) string {
	switch r.ComponentType {
	case model.ComponentSkill:
		return path.Join(rel, "SKILL.md")
	default:
		return rel
	}
}
