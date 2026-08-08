package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/maquina-app/equipr/internal/config"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/state"
)

// app carries the resolved filesystem layout and stores for a single command
// invocation. Keeping it a struct makes the CLI testable with a temp $HOME.
type app struct {
	paths    config.Paths
	sources  *config.SourcesStore
	installs *state.Store
}

func newApp() *app {
	p := config.NewPaths()
	return &app{
		paths:    p,
		sources:  config.NewSourcesStore(p.SourcesPath()),
		installs: state.NewStore(p.LockPath(), filepath.Join(p.StateDir, "installs.json")),
	}
}

// writeJSON pretty-prints v as JSON to the command's stdout. Used by the
// --json flag on list/show/status/doctor for scripting.
func writeJSON(cmd *cobra.Command, v any) error {
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// jsonFlag reports whether the command's --json flag is set.
func jsonFlag(cmd *cobra.Command) bool {
	b, _ := cmd.Flags().GetBool("json")
	return b
}

// yesFlag reports whether the global --yes flag is set.
func yesFlag(cmd *cobra.Command) bool {
	b, _ := cmd.Flags().GetBool("yes")
	return b
}

// allSources loads the source registry.
func (a *app) allSources() ([]*model.Source, error) {
	return a.sources.Load()
}

// home returns the effective $HOME for install operations. Tests set HOME to a
// temp dir; we also honor it directly.
func home() string {
	if h := os.Getenv("HOME"); h != "" {
		return h
	}
	return ""
}
