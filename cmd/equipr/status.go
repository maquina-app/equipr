package main

import (
	"github.com/spf13/cobra"
	"github.com/maquina-app/equipr/internal/install"
)

func newStatusCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Report the state of every recorded install (read-only)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStatus(cmd)
		},
	}
	cmd.Flags().Bool("json", false, "output as JSON for scripting")
	return cmd
}

func runStatus(cmd *cobra.Command) error {
	a := newApp()
	entries, err := install.Status(a.installs, a.sources)
	if err != nil {
		return err
	}
	if jsonFlag(cmd) {
		if entries == nil {
			entries = []install.StatusEntry{}
		}
		return writeJSON(cmd, map[string]any{"entries": entries})
	}
	if len(entries) == 0 {
		cmd.Println("No installs recorded. Run `equipr install <source>/<plugin>` first.")
		return nil
	}

	cmd.Printf("%-10s %-22s %-14s %-7s %-5s %s\n", "STATE", "COMPONENT", "SOURCE/PLUGIN", "AGENT", "MECH", "TARGET")
	cmd.Println("------------------------------------------------------------")
	for _, e := range entries {
		cmd.Printf("%-10s %-22s %-14s %-7s %-5s %s\n",
			e.State,
			e.Component+"("+componentShort(string(e.ComponentType))+")",
			e.SourceID+"/"+e.Plugin,
			e.Agent,
			e.Mechanism,
			e.Target,
		)
	}
	return nil
}

func componentShort(t string) string {
	switch t {
	case "skill":
		return "s"
	case "command":
		return "c"
	case "mcp":
		return "m"
	}
	return "?"
}
