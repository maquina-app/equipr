package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/state"
)

// scopeOptions holds the --scope/--root pair shared by install, uninstall,
// update, status, and doctor.
type scopeOptions struct {
	scope string
	root  string
}

func addScopeFlags(cmd *cobra.Command, o *scopeOptions) {
	cmd.Flags().StringVar(&o.scope, "scope", string(agent.ScopeUser),
		"where to install: user (your agents' personal config) or project (one directory)")
	cmd.Flags().StringVar(&o.root, "root", "",
		"project directory for --scope project (default: current directory)")
}

// resolve turns the flags into a Scope. The user scope is rooted at home; the
// project scope at --root (default: the working directory), made absolute and
// symlink-free so records and exclude lines are computed from one canonical
// path.
func (o *scopeOptions) resolve(cmd *cobra.Command, home string) (agent.Scope, error) {
	switch agent.ScopeKind(o.scope) {
	case agent.ScopeUser:
		if cmd.Flags().Changed("root") {
			return agent.Scope{}, fmt.Errorf("--root only applies with --scope project")
		}
		if home == "" {
			// Exit 4, the documented environment code: user scope resolves
			// every agent path under the home dir, so without one nothing can
			// be placed or removed safely (project scope does not need it).
			return agent.Scope{}, errEnv("HOME is not set")
		}
		return agent.User(home), nil
	case agent.ScopeProject:
		root := o.root
		if root == "" {
			wd, err := os.Getwd()
			if err != nil {
				return agent.Scope{}, err
			}
			root = wd
		}
		abs, err := filepath.Abs(root)
		if err != nil {
			return agent.Scope{}, err
		}
		fi, err := os.Stat(abs)
		if err != nil {
			return agent.Scope{}, errNotFound("project root %s does not exist", abs)
		}
		if !fi.IsDir() {
			return agent.Scope{}, errNotFound("project root %s is not a directory", abs)
		}
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			abs = real
		}
		return agent.Project(abs), nil
	default:
		return agent.Scope{}, fmt.Errorf("invalid --scope %q (want user|project)", o.scope)
	}
}

// projectDir is where a project root keeps equipr's own files.
func projectDir(root string) string { return filepath.Join(root, ".equipr") }

// storeFor returns the install manifest for a scope: the user one under
// $XDG_STATE_HOME, or the one inside a project root. A project root's records
// and lock live with it, so deleting the worktree deletes them too, and two
// roots never contend for one lock.
func (a *app) storeFor(s agent.Scope) *state.Store {
	if !s.IsProject() {
		return a.installs
	}
	d := projectDir(s.Base)
	return state.NewStore(filepath.Join(d, "equipr.lock"), filepath.Join(d, "installs.json"))
}
