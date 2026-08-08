package main

import (
	"fmt"

	"github.com/maquina-app/equipr/internal/model"
	"github.com/spf13/cobra"
)

func newListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list [source-id]",
		Short: "List added sources, or plugins within a source",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a := newApp()
			sources, err := a.allSources()
			if err != nil {
				return err
			}
			if len(args) == 1 {
				return runListSource(cmd, sources, args[0])
			}
			return runListAll(cmd, sources)
		},
	}
	cmd.Flags().Bool("json", false, "output as JSON for scripting")
	return cmd
}

func runListAll(cmd *cobra.Command, sources []*model.Source) error {
	if jsonFlag(cmd) {
		out := make([]sourceSummary, 0, len(sources))
		for _, s := range sources {
			out = append(out, summarizeSource(s))
		}
		return writeJSON(cmd, map[string]any{"sources": out})
	}
	if len(sources) == 0 {
		cmd.Println("No sources added. Run `equipr add <origin>` first.")
		return nil
	}
	for _, s := range sources {
		fmt.Fprintf(cmd.OutOrStderr(), "%s\t%s\t%d plugin(s)\n", s.ID, s.Type, len(s.Plugins))
	}
	return nil
}

func runListSource(cmd *cobra.Command, sources []*model.Source, id string) error {
	s, err := findSource(sources, id)
	if err != nil {
		return errNotFound("%v", err)
	}
	if jsonFlag(cmd) {
		return writeJSON(cmd, map[string]any{"source": summarizeSource(s)})
	}
	cmd.Printf("%s (%s)\n", s.ID, s.Type)
	for _, p := range s.Plugins {
		cmd.Printf("  %s\t%s\n", p.Name, p.Version)
	}
	return nil
}
