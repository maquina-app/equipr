// Package state persists the install manifest (installs.json) and guards
// concurrent writes with a flock-based lock (equipr.lock).
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
	"github.com/maquina-app/equipr/internal/model"
)

// InstallRecord records a single component installed into one agent.
type InstallRecord struct {
	ID            string              `json:"id"`
	SourceID      string              `json:"source_id"`
	Plugin        string              `json:"plugin"`
	Component     string              `json:"component"`
	ComponentType model.ComponentType `json:"component_type"`
	Agent         string              `json:"agent"`
	Mechanism     string              `json:"mechanism"`
	Target        string              `json:"target"`
	SourcePath    string              `json:"source_path"`
	Hash          string              `json:"hash,omitempty"`
	// ResolvedSHA is the commit a pinned source was at when this component was
	// installed from it. Empty for unpinned sources, which keeps their records
	// byte-identical to 0.4.0.
	ResolvedSHA string    `json:"resolved_sha,omitempty"`
	InstalledAt time.Time `json:"installed_at"`
}

// Store reads and writes the install manifest under an exclusive lock.
type Store struct {
	lockPath string
	dataPath string
}

// NewStore returns a Store with the given lock and manifest paths.
func NewStore(lockPath, dataPath string) *Store {
	return &Store{lockPath: lockPath, dataPath: dataPath}
}

// Lock acquires the exclusive lock. The caller must release it.
func (s *Store) Lock() (*flock.Flock, error) {
	if err := os.MkdirAll(filepath.Dir(s.lockPath), 0o755); err != nil {
		return nil, err
	}
	fl := flock.New(s.lockPath)
	if err := fl.Lock(); err != nil {
		return nil, fmt.Errorf("acquire lock %s: %w", s.lockPath, err)
	}
	return fl, nil
}

// Load returns the install records. A missing file yields an empty slice.
func (s *Store) Load() ([]*InstallRecord, error) {
	raw, err := os.ReadFile(s.dataPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", s.dataPath, err)
	}
	var recs []*InstallRecord
	if err := json.Unmarshal(raw, &recs); err != nil {
		return nil, fmt.Errorf("parse %s: %w", s.dataPath, err)
	}
	return recs, nil
}

// Save atomically writes the install records.
func (s *Store) Save(recs []*InstallRecord) error {
	if err := os.MkdirAll(filepath.Dir(s.dataPath), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(recs, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := s.dataPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.dataPath)
}
