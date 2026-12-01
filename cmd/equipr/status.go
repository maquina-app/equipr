package main

import (
	"fmt"
	"text/tabwriter"

	"github.com/maquina-app/equipr/internal/install"
	"github.com/spf13/cobra"
)

func newStatusCmd() *cobra.Command {
	var so scopeOptions
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Report the state of every recorded install (read-only)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStatus(cmd, &so)
		},
	}
	cmd.Flags().Bool("json", false, "output as JSON for scripting")
	addScopeFlags(cmd, &so)
	return cmd
}

func runStatus(cmd *cobra.Command, so *scopeOptions) error {
	a := newApp()
	scope, err := so.resolve(cmd, home())
	if err != nil {
		return err
	}
	entries, err := install.StatusIn(scope, a.storeFor(scope), a.sources)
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
		outf(cmd, "No installs recorded. Run `equipr install <source>/<plugin>` first.\n")
		return nil
	}

	// Columns are sized from the rows, not guessed: the widths were fixed, so a
	// component or source name wider than its slot shoved every column right of
	// it out of alignment — and every real plugin name is wider than the guess.
	// The old fixed-width rule under the header is gone with them; it never
	// matched the table it underlined.
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "STATE\tCOMPONENT\tSOURCE/PLUGIN\tAGENT\tMECH\tTARGET")
	for _, e := range entries {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n",
			e.State,
			e.Component+"("+componentShort(string(e.ComponentType))+")",
			e.SourceID+"/"+e.Plugin,
			e.Agent,
			e.Mechanism,
			e.Target,
		)
	}
	return w.Flush()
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
