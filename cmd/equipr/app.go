package main

import (
	"github.com/maquina-app/equipr/internal/config"
	"github.com/maquina-app/equipr/internal/model"
)

// app carries the resolved filesystem layout and stores for a single command
// invocation. Keeping it a struct makes the CLI testable with a temp $HOME.
type app struct {
	paths  config.Paths
	sources *config.SourcesStore
}

func newApp() *app {
	p := config.NewPaths()
	return &app{
		paths:   p,
		sources: config.NewSourcesStore(p.SourcesPath()),
	}
}

// allSources loads the source registry.
func (a *app) allSources() ([]*model.Source, error) {
	return a.sources.Load()
}
