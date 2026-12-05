package main

import (
	"encoding/json"
	"fmt"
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

// outf writes normal command output to stdout.
//
// cobra's cmd.Print/Printf/Println family writes to *stderr* by design (it is
// meant for usage and error text), so using it for results made `equipr list >
// file` produce an empty file. Progress and diagnostics still use PrintErrf.
func outf(cmd *cobra.Command, format string, args ...any) {
	fmt.Fprintf(cmd.OutOrStdout(), format, args...)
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

// home returns the effective home dir for install operations. os.UserHomeDir
// resolves the platform-appropriate variable: $HOME on Unix, USERPROFILE on
// Windows — HOME alone left the shipped windows builds broken (bare
// cmd/PowerShell do not export HOME). An empty result means "unset", which
// callers surface as a loud environment error (exit 4) rather than silently
// resolving agent config paths relative to the cwd.
func home() string {
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return h
	}
	return ""
}
