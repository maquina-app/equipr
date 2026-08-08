package main

import (
	"os"
	"path/filepath"

	"github.com/maquina-app/equipr/internal/config"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/state"
)

// app carries the resolved filesystem layout and stores for a single command
// invocation. Keeping it a struct makes the CLI testable with a temp $HOME.
type app struct {
	paths   config.Paths
	sources *config.SourcesStore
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
