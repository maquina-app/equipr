package main

import (
	"path/filepath"
	"strings"

	"github.com/maquina-app/equipr/internal/fetchr"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/source"
	"github.com/spf13/cobra"
)

func newAddCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add <origin>",
		Short: "Add a source (marketplace, Agent Plugins repo, npm package, or archive URL)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAdd(cmd, args[0])
		},
	}
	cmd.Flags().Bool("json", false, "output as JSON for scripting")
	return cmd
}

func runAdd(cmd *cobra.Command, origin string) error {
	a := newApp()
	if err := a.paths.Ensure(); err != nil {
		return err
	}

	id := source.IDFromOrigin(origin)
	dest := filepath.Join(a.paths.CacheDir, "sources", id)

	// Classify the origin (git / npm / archive) and fetch it (spec §8). Re-add
	// of an existing source refreshes: git pulls, npm/archive re-fetch.
	kind := source.DetectOrigin(origin)
	cmd.PrintErrf("Fetching %s\n", origin)
	sha, err := fetchr.Fetch(kind, origin, dest)
	if err != nil {
		return err
	}

	src, err := source.Load(dest, id, origin, sha)
	if err != nil {
		return err
	}
	src.Digest = source.TreeDigest(dest)

	// sources.json is shared with update/remove, which mutate it under the
	// equipr lock; take the same lock here so a concurrent run cannot clobber
	// the registry.
	lock, err := a.installs.Lock()
	if err != nil {
		return err
	}
	defer lock.Unlock()

	list, err := a.allSources()
	if err != nil {
		return err
	}
	list = upsertSource(list, src)
	if err := a.sources.Save(list); err != nil {
		return err
	}

	if jsonFlag(cmd) {
		return writeJSON(cmd, map[string]any{"source": summarizeSource(src)})
	}
	outf(cmd, "Added %s (%s, fetched via %s) with %d plugin(s)\n", src.ID, src.Type, src.Kind, len(src.Plugins))
	for _, p := range src.Plugins {
		outf(cmd, "  - %s %s\n", p.Name, p.Version)
	}
	if n := len(src.UnsupportedPlugins); n > 0 {
		cmd.PrintErrf("Skipped %d plugin(s) whose source form equipr cannot fetch: %s\n",
			n, strings.Join(src.UnsupportedPlugins, ", "))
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
