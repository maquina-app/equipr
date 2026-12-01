package main

import (
	"github.com/spf13/cobra"

	"github.com/maquina-app/equipr/internal/gitexclude"
	"github.com/maquina-app/equipr/internal/install"
)

func newUninstallCmd() *cobra.Command {
	var so scopeOptions
	cmd := &cobra.Command{
		Use:   "uninstall <source>/<plugin>[:<component>]",
		Short: "Remove an installed plugin (or one component) from agents",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUninstall(cmd, args[0], &so)
		},
	}
	cmd.Flags().Bool("json", false, "output as JSON for scripting")
	addScopeFlags(cmd, &so)
	return cmd
}

func runUninstall(cmd *cobra.Command, target string, so *scopeOptions) error {
	a := newApp()
	home := home()
	scope, err := so.resolve(cmd, home)
	if err != nil {
		return err
	}
	sid, pid, comp := splitTargetComponent(target)

	res, err := install.Uninstall(install.UninstallParams{
		Home:      home,
		Scope:     scope,
		State:     a.storeFor(scope),
		SourceID:  sid,
		Plugin:    pid,
		Component: comp,
	})
	if err != nil {
		return err
	}

	// Shrink the root's exclude block to what is still installed. Only an
	// existing block is touched: a root installed with --no-git-exclude stays
	// out of info/exclude.
	if scope.IsProject() {
		repo, _ := gitexclude.Resolve(scope.Base)
		if err := dropEmptyProjectMCP(scope, repo, res.Removed); err != nil {
			return err
		}
		if repo != nil && repo.HasBlock() {
			if _, err := syncExclude(scope, repo, res.Remaining); err != nil {
				return err
			}
		}
	}

	if jsonFlag(cmd) {
		return writeJSON(cmd, map[string]any{"removed": res.Removed})
	}
	outf(cmd, "Uninstalled %d record(s):\n", len(res.Removed))
	for _, r := range res.Removed {
		outf(cmd, "  [%s] %s (%s -> %s)\n", r.Agent, r.Component, r.Mechanism, install.RelTarget(scope, r.Target))
	}
	return nil
}
