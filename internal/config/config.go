// Package config resolves the equipr XDG directory layout (spec §4) and
// manages the sources registry (sources.json).
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/adrg/xdg"
	"github.com/maquina-app/equipr/internal/model"
)

// Paths holds the equipr directories resolved from the XDG Base Directory
// layout. All paths are created on first access via Ensure.
type Paths struct {
	// ConfigDir is $XDG_CONFIG_HOME/equipr (config.toml lives here).
	ConfigDir string
	// StateDir is $XDG_STATE_HOME/equipr (sources.json, installs.json,
	// equipr.lock live here).
	StateDir string
	// CacheDir is $XDG_CACHE_HOME/equipr (fetched source clones live here).
	CacheDir string
}

// NewPaths resolves the equipr directories from the platform XDG defaults.
func NewPaths() Paths {
	return Paths{
		ConfigDir: filepath.Join(xdg.ConfigHome, "equipr"),
		StateDir:  filepath.Join(xdg.StateHome, "equipr"),
		CacheDir:  filepath.Join(xdg.CacheHome, "equipr"),
	}
}

// Ensure creates the config/state/cache directories, returning an error if any
// cannot be created.
func (p Paths) Ensure() error {
	for _, d := range []string{p.ConfigDir, p.StateDir, p.CacheDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("ensure dir %s: %w", d, err)
		}
	}
	return nil
}

// LockPath returns the path to the global equipr lock file.
func (p Paths) LockPath() string {
	return filepath.Join(p.StateDir, "equipr.lock")
}

// SourcesPath returns the path to sources.json.
func (p Paths) SourcesPath() string {
	return filepath.Join(p.StateDir, "sources.json")
}

// SourcesStore reads and writes the sources registry.
type SourcesStore struct {
	path string
}

// NewSourcesStore returns a SourcesStore backed by the given sources.json path.
func NewSourcesStore(path string) *SourcesStore {
	return &SourcesStore{path: path}
}

// Load returns the registered sources. A missing file yields an empty slice.
func (s *SourcesStore) Load() ([]*model.Source, error) {
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", s.path, err)
	}
	var list []*model.Source
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("parse %s: %w", s.path, err)
	}
	return list, nil
}

// Save writes the sources registry, creating parent dirs as needed.
func (s *SourcesStore) Save(list []*model.Source) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
