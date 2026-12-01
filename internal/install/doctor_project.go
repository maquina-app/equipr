package install

import (
	"fmt"

	"github.com/maquina-app/equipr/internal/agent"
)

// doctorProject checks one project root's records: orphaned records, and
// targets that are missing or modified. Agent config dirs under $HOME say
// nothing about a project install, so vanished-config-dir does not apply.
func doctorProject(p DoctorParams, scope agent.Scope) ([]DoctorIssue, error) {
	recs, err := loadRecords(p.State, scope)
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
		label := fmt.Sprintf("%s/%s (%s)", r.Plugin, r.Component, r.Agent)
		rel := RelTarget(scope, r.Target)
		if !registered[r.SourceID] {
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
	}
	return issues, nil
}
