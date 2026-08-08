package main

import (
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/maquina-app/equipr/internal/fetchr"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/source"
)

func newAddCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add <origin>",
		Short: "Add a source (marketplace or Agent Plugins repo)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAdd(cmd, args[0])
		},
	}
	return cmd
}

func runAdd(cmd *cobra.Command, origin string) error {
	a := newApp()
	if err := a.paths.Ensure(); err != nil {
		return err
	}

	id := source.IDFromOrigin(origin)
	// Re-add of an existing source is treated as a refresh (Phase 4 update
	// covers propagation; here we simply re-fetch and replace metadata).
	dest := filepath.Join(a.paths.CacheDir, "sources", id)

	cmd.Println("Fetching", origin)
	if _, err := os.Stat(dest); err == nil {
		// already cloned → pull to refresh
		sha, err := fetchr.GitPull(dest)
		if err != nil {
			return err
		}
		_ = sha
	} else {
		if _, err := fetchr.GitClone(origin, dest); err != nil {
			return err
		}
	}
	sha, err := fetchr.GitHeadSHA(dest)
	if err != nil {
		return err
	}

	src, err := source.Load(dest, id, origin, sha)
	if err != nil {
		return err
	}

	list, err := a.allSources()
	if err != nil {
		return err
	}
	list = upsertSource(list, src)
	if err := a.sources.Save(list); err != nil {
		return err
	}

	cmd.Printf("Added %s (%s) with %d plugin(s)\n", src.ID, src.Type, len(src.Plugins))
	for _, p := range src.Plugins {
		cmd.Printf("  - %s %s\n", p.Name, p.Version)
	}
	return nil
}

// upsertSource replaces an existing source with the same ID, or appends.
func upsertSource(list []*model.Source, add *model.Source) []*model.Source {
	for i, s := range list {
		if s.ID == add.ID {
			list[i] = add
			return list
		}
	}
	return append(list, add)
}
