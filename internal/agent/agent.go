// Package agent models the four target coding agents equipr can install into,
// their detection rules, and the per-agent install mechanism (copy vs symlink)
// mandated by spec §10.2.
package agent

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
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
	// ProjectSkillsDir returns the agent's project-level skills directory under
	// a project root, or is nil when no project layout is verified for it.
	ProjectSkillsDir func(root string) string
	// ProjectMCPPath returns the agent's project-level MCP config file under a
	// project root, or is nil when none is verified.
	ProjectMCPPath func(root string) string
	// Mechanism is the fixed install mechanism for this agent.
	Mechanism Mechanism
	// ConfigDir returns the agent's config/home dir (used for detection).
	ConfigDir func(home string) string
	// Binary is the executable the agent installs on $PATH. Detection needs it
	// alongside ConfigDir because neither signal alone is reliable: a freshly
	// installed agent has no config dir until its first run, and a config dir
	// outlives an uninstalled agent.
	Binary string
}

// Presence records whether an agent is present under a given $HOME, and on
// what evidence — so a prompt can show the user why an agent is offered.
type Presence struct {
	Agent *Agent
	// ConfigDir is the agent's config dir when it exists, else "".
	ConfigDir string
	// BinaryPath is the resolved executable when it is on $PATH, else "".
	BinaryPath string
}

// Present reports whether the agent counts as installed or configured.
func (p Presence) Present() bool { return p.ConfigDir != "" || p.BinaryPath != "" }

// Evidence describes the presence in one short phrase, for prompt labels.
func (p Presence) Evidence() string {
	switch {
	case p.ConfigDir != "" && p.BinaryPath != "":
		return "configured, on PATH"
	case p.ConfigDir != "":
		return "configured"
	case p.BinaryPath != "":
		return "on PATH"
	}
	return "not found"
}

// Presences reports every known agent's presence under home, sorted by ID.
func Presences(home string) []Presence {
	out := make([]Presence, 0, len(All()))
	for _, a := range All() {
		var p Presence
		p.Agent = a
		if dir := a.ConfigDir(home); dirExists(dir) {
			p.ConfigDir = dir
		}
		if a.Binary != "" {
			if path, err := exec.LookPath(a.Binary); err == nil {
				p.BinaryPath = path
			}
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Agent.ID < out[j].Agent.ID })
	return out
}

// Present returns the presences of agents that are installed or configured.
func Present(home string) []Presence {
	var out []Presence
	for _, p := range Presences(home) {
		if p.Present() {
			out = append(out, p)
		}
	}
	return out
}

// Agents extracts the agents from a presence list, preserving order.
func Agents(present []Presence) []*Agent {
	out := make([]*Agent, 0, len(present))
	for _, p := range present {
		out = append(out, p.Agent)
	}
	return out
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// allAgents is the registry backing All(); the package must never hand these
// pointers out directly, because callers legitimately apply per-run overrides
// (the --mechanism flag mutates Agent.Mechanism) to the returned agents.
var allAgents = []*Agent{claudeCode, codex, openCode, pi}

// All returns the four agents in a stable order as fresh copies. Handing out
// the package-level pointers made `--mechanism` a permanent mutation of the
// singletons — harmless only while processes are single-run; anything that
// composes commands (tests reusing the command tree) would inherit the
// override into later runs.
func All() []*Agent {
	out := make([]*Agent, 0, len(allAgents))
	for _, a := range allAgents {
		c := *a
		out = append(out, &c)
	}
	return out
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

// Detect returns the agents that are present under the given $HOME — either
// configured (their config dir exists) or installed (their binary is on
// $PATH). Absent agents are skipped during install.
func Detect(home string) []*Agent { return Agents(Present(home)) }

// DetectByIDSplits returns the agents in ids that are detected (present) under
// home, plus the requested ids that matched nothing — so callers can warn
// about silently skipped targets instead of installing into an unnoticed
// subset.
func DetectByIDSplits(home string, ids []ID) ([]*Agent, []ID, error) {
	detected := map[ID]bool{}
	for _, a := range Detect(home) {
		detected[a.ID] = true
	}
	var missing []ID
	var agents []*Agent
	for _, id := range ids {
		a, err := ByID(id)
		if err != nil {
			return nil, nil, err
		}
		aCopy := *a // registry copies, like All()
		if detected[a.ID] {
			agents = append(agents, &aCopy)
		} else {
			missing = append(missing, a.ID)
		}
	}
	return agents, missing, nil
}

// DetectByIDs returns the agents in ids that are detected (present) under home,
// ignoring the ones that matched nothing. Prefer DetectByIDSplits when a
// caller should tell the user that requested agents were skipped.
func DetectByIDs(home string, ids []ID) ([]*Agent, error) {
	agents, _, err := DetectByIDSplits(home, ids)
	return agents, err
}

// OnPath returns the presences of agents whose binary is on $PATH, with the
// config-dir signal dropped. It is project-scope detection: a project directory
// rarely holds an agent config folder, and a config dir under $HOME says
// nothing about whether the agent will run in this project.
func OnPath() []Presence {
	var out []Presence
	for _, p := range Presences("") {
		if p.BinaryPath != "" {
			p.ConfigDir = ""
			out = append(out, p)
		}
	}
	return out
}
