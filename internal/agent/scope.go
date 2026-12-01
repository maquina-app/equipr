package agent

import (
	"fmt"
	"path/filepath"

	"github.com/maquina-app/equipr/internal/errcode"
	"github.com/maquina-app/equipr/internal/model"
)

// ScopeKind says whose surfaces an install writes to.
type ScopeKind string

const (
	// ScopeUser installs into the agent's personal/global surfaces under $HOME
	// (~/.claude/skills, ~/.claude.json, ...). It is the 0.4.0 behavior and the
	// default.
	ScopeUser ScopeKind = "user"
	// ScopeProject installs into one directory (typically a git worktree), using
	// the agent's project-level layout (<root>/.claude/skills, <root>/.mcp.json).
	ScopeProject ScopeKind = "project"
)

// Scope is where an install lands: Base is $HOME for ScopeUser and the project
// root for ScopeProject.
type Scope struct {
	Kind ScopeKind
	Base string
}

// User returns the user scope rooted at home.
func User(home string) Scope { return Scope{Kind: ScopeUser, Base: home} }

// Project returns the project scope rooted at root.
func Project(root string) Scope { return Scope{Kind: ScopeProject, Base: root} }

// IsProject reports whether s is a project scope.
func (s Scope) IsProject() bool { return s.Kind == ScopeProject }

// ErrNoProjectLayout marks an agent whose project-level layout for a component
// kind is not verified. It is an environment error (exit 4): the agent exists,
// it just has nowhere equipr is confident it reads from inside a project.
var ErrNoProjectLayout = fmt.Errorf("%w: no verified project layout", errcode.ErrEnv)

func noLayout(a *Agent, kind string) error {
	return fmt.Errorf("%w: %s has no verified project-scope location for %s components",
		ErrNoProjectLayout, a.ID, kind)
}

// SkillsDirIn returns the directory skills and commands are placed in for s.
func (a *Agent) SkillsDirIn(s Scope) (string, error) {
	if !s.IsProject() {
		return a.SkillsDir(s.Base), nil
	}
	if a.ProjectSkillsDir == nil {
		return "", noLayout(a, "skill/command")
	}
	return a.ProjectSkillsDir(s.Base), nil
}

// MCPConfigPathIn returns the MCP config file MCP servers are merged into for s.
func (a *Agent) MCPConfigPathIn(s Scope) (string, error) {
	if !s.IsProject() {
		if p := a.MCPConfigPath(s.Base); p != "" {
			return p, nil
		}
		return "", fmt.Errorf("no MCP config path for agent %q", a.ID)
	}
	if a.ProjectMCPPath == nil {
		return "", noLayout(a, "mcp")
	}
	return a.ProjectMCPPath(s.Base), nil
}

// TargetPath returns where a component would be installed for this agent in
// scope s, without creating anything. It is used for pre-install conflict
// checks.
func (a *Agent) TargetPath(s Scope, comp model.Component) (string, error) {
	if comp.Type == model.ComponentMCP {
		return a.MCPConfigPathIn(s)
	}
	skills, err := a.SkillsDirIn(s)
	if err != nil {
		return "", err
	}
	switch comp.Type {
	case model.ComponentSkill:
		return filepath.Join(skills, comp.Name), nil
	case model.ComponentCommand:
		return filepath.Join(skills, comp.Name, "SKILL.md"), nil
	}
	return "", fmt.Errorf("unknown component type %q", comp.Type)
}
