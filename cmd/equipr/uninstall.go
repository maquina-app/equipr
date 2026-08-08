package main

import (
	"github.com/spf13/cobra"

	"github.com/maquina-app/equipr/internal/install"
)

func newUninstallCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "uninstall <source>/<plugin>[:<component>]",
		Short: "Remove an installed plugin (or one component) from agents",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUninstall(cmd, args[0])
		},
	}
	cmd.Flags().Bool("json", false, "output as JSON for scripting")
	return cmd
}

func runUninstall(cmd *cobra.Command, target string) error {
	a := newApp()
	home := home()
	sid, pid, comp := splitTargetComponent(target)

	res, err := install.Uninstall(install.UninstallParams{
		Home:      home,
		State:     a.installs,
		SourceID:  sid,
		Plugin:    pid,
		Component: comp,
	})
	if err != nil {
		return err
	}

	if jsonFlag(cmd) {
		return writeJSON(cmd, map[string]any{"removed": res.Removed})
	}
	cmd.Printf("Uninstalled %d record(s):\n", len(res.Removed))
	for _, r := range res.Removed {
		cmd.Printf("  [%s] %s (%s -> %s)\n", r.Agent, r.Component, r.Mechanism, r.Target)
	}
	return nil
}
