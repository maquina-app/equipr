// Package install orchestrates installing components into target agents,
// writing install records under the equipr state lock.
package install

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/state"
)

// Params describes one install run.
type Params struct {
	Home       string
	State      *state.Store
	Agents     []*agent.Agent   // target agents, already detected + selected
	Components []model.Component // components to install
	SourceID   string
	Plugin     *model.Plugin
	SourceDir  string // local dir of the plugin's content
}

// Result reports what was installed.
type Result struct {
	Records []*state.InstallRecord
}

// Run installs each component into each agent, then persists install records.
// The lock is held for the whole operation.
func Run(p Params) (*Result, error) {
	lock, err := p.State.Lock()
	if err != nil {
		return nil, err
	}
	defer lock.Unlock()

	existing, err := p.State.Load()
	if err != nil {
		return nil, err
	}
	// Start from records not owned by this source/plugin so we don't duplicate
	// on re-install.
	kept := filterOut(existing, p.SourceID, p.Plugin.Name)

	installed := make([]*agent.Installed, 0, len(p.Agents)*len(p.Components))
	for _, a := range p.Agents {
		for _, c := range p.Components {
			var placement *agent.Installed
			switch c.Type {
			case model.ComponentSkill:
				placement, err = a.InstallSkill(p.Home, p.SourceDir, c)
			case model.ComponentCommand:
				placement, err = a.InstallCommand(p.Home, p.SourceDir, c)
			case model.ComponentMCP:
				entry, ok := mcpByName(p.Plugin.MCPServers, c.Name)
				if !ok {
					return nil, fmt.Errorf("MCP server %q not found in plugin %q", c.Name, p.Plugin.Name)
				}
				placement, err = a.InstallMCP(p.Home, entry)
			default:
				continue
			}
			if err != nil {
				return nil, err
			}
			installed = append(installed, placement)
		}
	}

	for _, ins := range installed {
		rec := &state.InstallRecord{
			ID:            recordID(p.SourceID, p.Plugin.Name, ins),
			SourceID:      p.SourceID,
			Plugin:        p.Plugin.Name,
			Component:     ins.Component,
			ComponentType: ins.ComponentType,
			Agent:         string(ins.AgentID),
			Mechanism:     string(ins.Mechanism),
			Target:        ins.Target,
			SourcePath:    ins.SourcePath,
			Hash:          hashOf(ins.SourcePath),
			InstalledAt:   timeNow(),
		}
		kept = append(kept, rec)
	}

	if err := p.State.Save(kept); err != nil {
		return nil, err
	}
	return &Result{Records: installedRecords(kept)}, nil
}

// filterOut returns records whose (source, plugin) do not match.
func filterOut(recs []*state.InstallRecord, sourceID, plugin string) []*state.InstallRecord {
	var out []*state.InstallRecord
	for _, r := range recs {
		if r.SourceID == sourceID && r.Plugin == plugin {
			continue
		}
		out = append(out, r)
	}
	return out
}

func installedRecords(recs []*state.InstallRecord) []*state.InstallRecord {
	return recs
}

// mcpByName finds an MCPEntry by name in a plugin's server list.
func mcpByName(servers []model.MCPEntry, name string) (model.MCPEntry, bool) {
	for _, s := range servers {
		if s.Name == name {
			return s, true
		}
	}
	return model.MCPEntry{}, false
}

// timeNow is a variable so tests can override it.
var timeNow = time.Now

func recordID(sourceID, plugin string, ins *agent.Installed) string {
	return fmt.Sprintf("%s/%s/%s@%s", sourceID, plugin, ins.Component, ins.AgentID)
}

// hashOf computes a content hash of the installed source (dir or file) so
// updates can detect local modifications (spec §10.3). A symlink is resolved
// first so a symlinked skill directory hashes the content it points at.
func hashOf(path string) string {
	h := sha256.New()
	info, err := os.Lstat(path)
	if err != nil {
		return ""
	}
	if info.Mode()&os.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return ""
		}
		return hashOf(resolved)
	}
	if info.IsDir() {
		filepath.Walk(path, func(p string, fi os.FileInfo, err error) error {
			if err != nil || fi.IsDir() {
				return nil
			}
			f, err := os.Open(p)
			if err != nil {
				return nil
			}
			defer f.Close()
			io.Copy(h, f)
			return nil
		})
	} else {
		f, err := os.Open(path)
		if err == nil {
			defer f.Close()
			io.Copy(h, f)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}
