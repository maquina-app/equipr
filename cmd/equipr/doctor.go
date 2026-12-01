package main

import (
	"github.com/spf13/cobra"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/gitexclude"
	"github.com/maquina-app/equipr/internal/install"
)

func newDoctorCmd() *cobra.Command {
	var so scopeOptions
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check install health (broken symlinks, vanished config dirs, orphaned records, modified cache)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDoctor(cmd, &so)
		},
	}
	cmd.Flags().Bool("json", false, "output as JSON for scripting")
	addScopeFlags(cmd, &so)
	return cmd
}

func runDoctor(cmd *cobra.Command, so *scopeOptions) error {
	a := newApp()
	home := home()
	scope, err := so.resolve(cmd, home)
	if err != nil {
		return err
	}
	issues, err := install.Doctor(install.DoctorParams{
		Home:    home,
		Scope:   scope,
		State:   a.storeFor(scope),
		Sources: a.sources,
		Repo:    projectRepo(scope),
	})
	if err != nil {
		return err
	}
	if jsonFlag(cmd) {
		if issues == nil {
			issues = []install.DoctorIssue{}
		}
		if err := writeJSON(cmd, map[string]any{"issues": issues}); err != nil {
			return err
		}
	} else if len(issues) == 0 {
		outf(cmd, "No issues found.\n")
	} else {
		outf(cmd, "%d issue(s) found:\n", len(issues))
		for _, is := range issues {
			outf(cmd, "  [%s] %s\n", is.Kind, is.Detail)
		}
	}
	// §14: doctor exits non-zero when it found issues.
	if len(issues) > 0 {
		return exitErr(ExitDoctor, nil)
	}
	return nil
}

// projectRepo is the git work tree holding a project root, or nil.
func projectRepo(scope agent.Scope) *gitexclude.Repo {
	if !scope.IsProject() {
		return nil
	}
	repo, _ := gitexclude.Resolve(scope.Base)
	return repo
}
