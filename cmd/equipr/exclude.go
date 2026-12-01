package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path"

	"github.com/spf13/cobra"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/errcode"
	"github.com/maquina-app/equipr/internal/gitexclude"
	"github.com/maquina-app/equipr/internal/install"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/state"
)

// excludeOptions are install's git-exclusion flags (project scope only).
type excludeOptions struct {
	gitExclude   bool
	noGitExclude bool
	allowTracked bool
}

func addExcludeFlags(cmd *cobra.Command, o *excludeOptions) {
	cmd.Flags().BoolVar(&o.gitExclude, "git-exclude", false,
		"with --scope project: list installed paths in the repo's info/exclude (default: on inside a git work tree)")
	cmd.Flags().BoolVar(&o.noGitExclude, "no-git-exclude", false,
		"with --scope project: do not touch info/exclude")
	cmd.Flags().BoolVar(&o.allowTracked, "allow-tracked", false,
		"with --scope project: merge MCP servers into a .mcp.json that git tracks")
}

// excludePlan is the resolved git-exclusion behavior for one install.
type excludePlan struct {
	// repo is the git work tree holding the root, or nil outside one (or when
	// git is unavailable and exclusion was not explicitly requested).
	repo *gitexclude.Repo
	// write is whether this run maintains the root's exclude block.
	write bool
}

func (o *excludeOptions) resolve(cmd *cobra.Command, scope agent.Scope) (excludePlan, error) {
	changed := cmd.Flags().Changed("git-exclude") || cmd.Flags().Changed("no-git-exclude") ||
		cmd.Flags().Changed("allow-tracked")
	if !scope.IsProject() {
		if changed {
			return excludePlan{}, fmt.Errorf("--git-exclude, --no-git-exclude, and --allow-tracked only apply with --scope project")
		}
		return excludePlan{}, nil
	}
	if o.gitExclude && o.noGitExclude {
		return excludePlan{}, fmt.Errorf("--git-exclude and --no-git-exclude are mutually exclusive")
	}
	explicit := o.gitExclude
	repo, err := gitexclude.Resolve(scope.Base)
	if err != nil {
		if explicit {
			return excludePlan{}, err
		}
		repo = nil
	}
	if repo == nil && explicit {
		return excludePlan{}, fmt.Errorf("%w: --git-exclude: %s is not inside a git work tree", errcode.ErrEnv, scope.Base)
	}
	return excludePlan{repo: repo, write: repo != nil && !o.noGitExclude}, nil
}

// trackedMCPGuard refuses to merge into a project .mcp.json that git tracks:
// the change would show in `git status` and could be committed by whoever (or
// whatever agent) works in the tree next. --allow-tracked merges anyway.
func trackedMCPGuard(cmd *cobra.Command, scope agent.Scope, plan excludePlan, allow bool) func(*agent.Agent, model.Component, string) error {
	if plan.repo == nil {
		return nil
	}
	warned := map[string]bool{}
	return func(a *agent.Agent, c model.Component, target string) error {
		if c.Type != model.ComponentMCP {
			return nil
		}
		rel := install.RelTarget(scope, target)
		if !plan.repo.Tracked(rel) {
			return nil
		}
		if !allow {
			return fmt.Errorf("%w: %s is tracked by git; merging MCP server %q into it would show in git status "+
				"(pass --allow-tracked to merge anyway)", errcode.ErrConflict, rel, c.Name)
		}
		if !warned[rel] {
			warned[rel] = true
			cmd.PrintErrf("Warning: %s is tracked by git; equipr's change to it will show in git status\n", rel)
		}
		return nil
	}
}

// excludePatterns lists what a root's exclude block must hold: every recorded
// install target (a command's whole <name>/ dir, not just its SKILL.md), the
// project MCP config unless git tracks it, and .equipr/ itself.
func excludePatterns(scope agent.Scope, repo *gitexclude.Repo, recs []*state.InstallRecord) []string {
	pats := []string{gitexclude.Pattern(".equipr", true)}
	for _, r := range recs {
		rel := install.RelTarget(scope, r.Target)
		switch r.ComponentType {
		case model.ComponentSkill:
			pats = append(pats, gitexclude.Pattern(rel, true))
		case model.ComponentCommand:
			pats = append(pats, gitexclude.Pattern(path.Dir(rel), true))
		case model.ComponentMCP:
			if !repo.Tracked(rel) {
				pats = append(pats, gitexclude.Pattern(rel, false))
			}
		}
	}
	return pats
}

// gitExcludeReport is the git_exclude object in install's JSON output.
type gitExcludeReport struct {
	File  string `json:"file"`
	Lines int    `json:"lines"`
}

// syncExclude rewrites the root's exclude block from recs.
func syncExclude(scope agent.Scope, repo *gitexclude.Repo, recs []*state.InstallRecord) (*gitExcludeReport, error) {
	n, err := repo.Sync(excludePatterns(scope, repo, recs))
	if err != nil {
		return nil, fmt.Errorf("update %s: %w", repo.ExcludeFile, err)
	}
	return &gitExcludeReport{File: repo.ExcludeFile, Lines: n}, nil
}

// dropEmptyProjectMCP deletes a project MCP config that uninstall left holding
// nothing at all — `{}` or `{"mcpServers": {}}` — and that git does not track.
// Without this, uninstalling everything leaves an untracked, empty .mcp.json
// in the tree that equipr itself created. Anything else in the file, or git
// tracking it, keeps it.
func dropEmptyProjectMCP(scope agent.Scope, repo *gitexclude.Repo, removed []*state.InstallRecord) error {
	seen := map[string]bool{}
	for _, r := range removed {
		if r.ComponentType != model.ComponentMCP || seen[r.Target] {
			continue
		}
		seen[r.Target] = true
		raw, err := os.ReadFile(r.Target)
		if err != nil {
			continue
		}
		var doc map[string]json.RawMessage
		if json.Unmarshal(raw, &doc) != nil {
			continue
		}
		empty := len(doc) == 0
		if len(doc) == 1 {
			var servers map[string]json.RawMessage
			if s, ok := doc["mcpServers"]; ok && json.Unmarshal(s, &servers) == nil && len(servers) == 0 {
				empty = true
			}
		}
		if !empty || (repo != nil && repo.Tracked(install.RelTarget(scope, r.Target))) {
			continue
		}
		if err := os.Remove(r.Target); err != nil {
			return err
		}
	}
	return nil
}
