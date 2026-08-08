// Package agent models the four target coding agents equipr can install into,
// their detection rules, and the per-agent install mechanism (copy vs symlink)
// mandated by spec §10.2.
package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/maquina-app/equipr/internal/model"
)

// ID identifies a target agent.
type ID string

const (
	ClaudeCode ID = "claude-code"
	Codex      ID = "codex"
	OpenCode   ID = "opencode"
	Pi         ID = "pi"
)

// Mechanism is how components are placed for an agent (spec §10.2).
type Mechanism string

const (
	// MechanismCopy copies component files into the agent's skills dir
	// (claude-code, codex).
	MechanismCopy Mechanism = "copy"
	// MechanismSymlink symlinks component folders into the agent's skills dir
	// (opencode, pi). Only individual-component symlinks are ever created —
	// never a whole-directory symlink.
	MechanismSymlink Mechanism = "symlink"
)

// Agent describes one target agent.
type Agent struct {
	ID ID
	// DisplayName is the human label used in prompts.
	DisplayName string
	// SkillsDir returns the agent's global skills directory for a $HOME.
	SkillsDir func(home string) string
	// Mechanism is the fixed install mechanism for this agent.
	Mechanism Mechanism
	// ConfigDir returns the agent's config/home dir (used for detection).
	ConfigDir func(home string) string
}

// All returns the four agents in a stable order.
func All() []*Agent {
	return []*Agent{claudeCode, codex, openCode, pi}
}

// ByID returns the agent matching id, or an error.
func ByID(id ID) (*Agent, error) {
	for _, a := range All() {
		if a.ID == id {
			return a, nil
		}
	}
	return nil, fmt.Errorf("unknown agent %q", id)
}

// Detect returns the agents whose config dir exists under the given $HOME.
// Absent agents are skipped during install.
func Detect(home string) []*Agent {
	var out []*Agent
	for _, a := range All() {
		info, err := os.Stat(a.ConfigDir(home))
		if err == nil && info.IsDir() {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// DetectByIDs returns the agents in ids that are detected (present) under home.
func DetectByIDs(home string, ids []ID) ([]*Agent, error) {
	detected := map[ID]bool{}
	for _, a := range Detect(home) {
		detected[a.ID] = true
	}
	var out []*Agent
	for _, id := range ids {
		a, err := ByID(id)
		if err != nil {
			return nil, err
		}
		if !detected[a.ID] {
			continue
		}
		out = append(out, a)
	}
	return out, nil
}

// TargetPath returns where a component would be installed for this agent,
// without creating anything. It is used for pre-install conflict checks.
func (a *Agent) TargetPath(home string, comp model.Component) string {
	skills := a.SkillsDir(home)
	switch comp.Type {
	case model.ComponentSkill:
		return filepath.Join(skills, comp.Name)
	case model.ComponentCommand:
		return filepath.Join(skills, comp.Name, "SKILL.md")
	case model.ComponentMCP:
		return a.MCPConfigPath(home)
	}
	return ""
}

// joinSkills is a helper for SkillsDir implementations.
func joinSkills(home string, rel string) string {
	return filepath.Join(home, rel)
}
