package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/fetchr"
	"github.com/maquina-app/equipr/internal/install"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/state"
	"github.com/maquina-app/equipr/internal/ui"
)

type installOptions struct {
	scope      scopeOptions
	exclude    excludeOptions
	agents     []string
	component  string
	mechanism  string
	onConflict string
}

func newInstallCmd() *cobra.Command {
	opts := &installOptions{}
	cmd := &cobra.Command{
		Use:   "install <source>/<plugin>[:<component>]",
		Short: "Install a plugin (or one component) into detected agents",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runInstall(cmd, args[0], opts)
		},
	}
	cmd.Flags().StringSliceVarP(&opts.agents, "agent", "a", nil, "target agent(s) (claude-code, codex, opencode, pi); repeatable")
	cmd.Flags().StringVarP(&opts.component, "component", "c", "", "install only this component (skill/command name)")
	cmd.Flags().StringVar(&opts.mechanism, "mechanism", "", "override install mechanism (copy|symlink)")
	cmd.Flags().StringVar(&opts.onConflict, "on-conflict", "prompt",
		"how to handle a locally-modified target: prompt|overwrite|skip|fail")
	cmd.Flags().Bool("json", false, "output as JSON for scripting")
	addScopeFlags(cmd, &opts.scope)
	addExcludeFlags(cmd, &opts.exclude)
	return cmd
}

func runInstall(cmd *cobra.Command, target string, opts *installOptions) error {
	a := newApp()
	home := home()
	scope, err := opts.scope.resolve(cmd, home)
	if err != nil {
		return err
	}
	if scope.IsProject() && opts.mechanism == string(agent.MechanismSymlink) {
		return fmt.Errorf("--mechanism symlink is not available with --scope project: " +
			"the link would point outside the project into equipr's cache")
	}
	exclude, err := opts.exclude.resolve(cmd, scope)
	if err != nil {
		return err
	}

	sid, pid, compName := splitTargetComponent(target)
	sources, err := a.allSources()
	if err != nil {
		return err
	}
	src, err := findSource(sources, sid)
	if err != nil {
		return err
	}
	plugin, err := findPlugin(src, pid)
	if err != nil {
		return err
	}
	srcDir := filepath.Join(src.LocalDir, plugin.SourceDir)
	if src.Ref != "" && src.ResolvedSHA != "" {
		if err := restorePinned(cmd, a, src); err != nil {
			return err
		}
	}
	if _, err := os.Stat(srcDir); err != nil {
		return fmt.Errorf("plugin source dir %s unavailable (run `equipr add %s` to fetch): %w", srcDir, src.Origin, err)
	}

	// Checked before the agent/component prompts so a plugin that genuinely
	// ships nothing installable fails immediately, and so the later
	// "nothing to install" case can only mean the user selected nothing.
	available := allComponents(plugin)
	if len(available) == 0 {
		return fmt.Errorf("plugin %q has no installable skill/command/mcp components", pid)
	}

	var targets []*agent.Agent
	if scope.IsProject() {
		targets, err = projectAgents(cmd, opts)
	} else {
		targets, err = userAgents(cmd, opts, home)
	}
	if err != nil {
		return err
	}
	// Apply --mechanism override if given (spec §10.2: explicit override flag).
	if opts.mechanism != "" {
		m := agent.Mechanism(opts.mechanism)
		if m != agent.MechanismCopy && m != agent.MechanismSymlink {
			return fmt.Errorf("invalid --mechanism %q (want copy|symlink)", opts.mechanism)
		}
		for _, t := range targets {
			t.Mechanism = m
		}
	}

	// Resolve components to install.
	var components []model.Component
	if compName == "" && yesFlag(cmd) {
		components = available
	} else {
		components, err = resolveComponents(cmd, plugin, compName)
		if err != nil {
			return err
		}
	}
	// The plugin has components (checked above), so an empty set here means the
	// interactive picker came back with nothing selected.
	if len(components) == 0 {
		return fmt.Errorf("no components selected from plugin %q (nothing installed)", pid)
	}

	// --yes assumes yes for the conflict prompt: an explicit --on-conflict
	// still wins, otherwise prompt conflicts auto-resolve as overwrite.
	policy := install.ConflictPolicy(opts.onConflict)
	if yesFlag(cmd) && !cmd.Flags().Changed("on-conflict") {
		policy = install.ConflictOverwrite
	}
	if err := validatePolicy(policy); err != nil {
		return err
	}

	res, err := install.Run(install.Params{
		Home:            home,
		Scope:           scope,
		State:           a.storeFor(scope),
		Agents:          targets,
		Components:      components,
		SourceID:        src.ID,
		Plugin:          plugin,
		SourceDir:       srcDir,
		ResolvedSHA:     src.ResolvedSHA,
		CacheDir:        a.paths.CacheDir,
		Policy:          policy,
		ConfirmConflict: installConfirm(),
		Guard:           trackedMCPGuard(cmd, scope, exclude, opts.exclude.allowTracked),
	})
	if err != nil {
		return err
	}
	var excludeReport *gitExcludeReport
	if exclude.write {
		if excludeReport, err = syncExclude(scope, exclude.repo, res.All); err != nil {
			return err
		}
	}

	if jsonFlag(cmd) {
		return writeJSON(cmd, buildInstallReport(scope, src, plugin, res, excludeReport))
	}
	// Skips go to stderr: stdout keeps exactly the 0.4.0 shape.
	for _, o := range res.Outcomes {
		if o.Result == install.OutcomeSkipped {
			cmd.PrintErrf("Skipped [%s] %s: %s\n", o.Agent, o.Component.Name, o.Reason)
		}
	}

	// Count what was placed, not what was requested: a skipped conflict means
	// fewer components landed than the user asked for.
	comps, agents := map[string]bool{}, map[string]bool{}
	for _, r := range res.Records {
		comps[r.Component] = true
		agents[r.Agent] = true
	}
	if len(res.Records) == 0 {
		outf(cmd, "Nothing installed (every target was skipped).\n")
		return nil
	}
	outf(cmd, "Installed %d component(s) into %d agent(s):\n", len(comps), len(agents))
	for _, r := range dedupeRecords(res.Records) {
		outf(cmd, "  [%s] %s (%s -> %s)\n", r.Agent, r.Component, r.Mechanism, r.Target)
	}
	return nil
}

// userAgents resolves target agents at user scope. An agent counts as present
// when it is configured under $HOME or its binary is on $PATH — a freshly
// installed agent has no config dir until its first run.
func userAgents(cmd *cobra.Command, opts *installOptions, home string) ([]*agent.Agent, error) {
	present := agent.Present(home)
	if len(present) == 0 {
		return nil, errEnv("no agents installed or configured under %s (looked for %s on $PATH and their config dirs)",
			home, strings.Join(agentIDs(agent.All()), ", "))
	}
	var targets []*agent.Agent
	var err error
	if len(opts.agents) > 0 {
		var missing []agent.ID
		targets, missing, err = agent.DetectByIDSplits(home, toAgentIDs(opts.agents))
		if err != nil {
			return nil, err
		}
		if len(targets) == 0 {
			return nil, errEnv("none of the requested agents are installed or configured under %s", home)
		}
		// Installing into a silent subset is how users end up with "it only
		// worked for one of my agents" bugs: a misspelled or absent agent id
		// must be visible, not skipped quietly.
		if len(missing) > 0 && !jsonFlag(cmd) {
			names := make([]string, 0, len(missing))
			for _, id := range missing {
				names = append(names, string(id))
			}
			cmd.PrintErrf("warning: skipping requested agent(s) not installed or configured under %s: %s\n",
				home, strings.Join(names, ", "))
		}
	} else if yesFlag(cmd) {
		// --yes: install into every present agent without prompting.
		targets = agent.Agents(present)
	} else {
		targets, err = ui.SelectAgents(present)
		if err != nil {
			return nil, err
		}
		if len(targets) == 0 {
			return nil, fmt.Errorf("no agents selected")
		}
	}

	return targets, nil
}

// projectAgents resolves target agents at project scope. Agents named with -a
// are taken as given — the caller is explicit, and files in a directory do not
// need the agent's binary. The picker offers only agents on $PATH, since a
// project rarely has an agent config folder. A non-interactive caller never
// gets an implicit choice: --yes requires -a.
func projectAgents(cmd *cobra.Command, opts *installOptions) ([]*agent.Agent, error) {
	if len(opts.agents) > 0 {
		var out []*agent.Agent
		for _, id := range toAgentIDs(opts.agents) {
			a, err := agent.ByID(id)
			if err != nil {
				return nil, err
			}
			out = append(out, a)
		}
		return out, nil
	}
	if yesFlag(cmd) {
		return nil, fmt.Errorf("--scope project with --yes needs at least one -a/--agent")
	}
	onPath := agent.OnPath()
	if len(onPath) == 0 {
		return nil, errEnv("no agents on $PATH (looked for %s); name one with -a",
			strings.Join(agentIDs(agent.All()), ", "))
	}
	targets, err := ui.SelectAgents(onPath)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("no agents selected")
	}
	return targets, nil
}

// dedupeRecords collapses records for the same agent/component (install can
// produce one record per agent, all with distinct targets).
func dedupeRecords(recs []*state.InstallRecord) []*state.InstallRecord {
	seen := map[string]bool{}
	var out []*state.InstallRecord
	for _, r := range recs {
		key := r.Agent + "/" + r.Component
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, r)
	}
	return out
}

// installConfirm returns the conflict-confirmation callback for install. It
// receives nil for a pre-existing target with no prior record.
func installConfirm() func(rec *state.InstallRecord) (bool, error) {
	return func(rec *state.InstallRecord) (bool, error) {
		label := "an existing target would be overwritten"
		if rec != nil {
			label = fmt.Sprintf("%s/%s (%s) is locally modified — %s", rec.Plugin, rec.Component, rec.Agent, rec.Target)
		}
		return ui.ConfirmOverwrite(label)
	}
}

// resolveComponents picks which components to install. If compName is given it
// must name a skill or command; otherwise the user is prompted.
func resolveComponents(cmd *cobra.Command, plugin *model.Plugin, compName string) ([]model.Component, error) {
	if compName != "" {
		for _, c := range plugin.Skills {
			if c.Name == compName {
				return []model.Component{c}, nil
			}
		}
		for _, c := range plugin.Commands {
			if c.Name == compName {
				return []model.Component{c}, nil
			}
		}
		for _, m := range plugin.MCPServers {
			if m.Name == compName {
				return []model.Component{{Type: model.ComponentMCP, Name: m.Name}}, nil
			}
		}
		return nil, fmt.Errorf("no skill, command, or MCP server named %q in plugin %q", compName, plugin.Name)
	}
	return ui.SelectComponents(plugin)
}

// splitTargetComponent splits "source/plugin:component".
func splitTargetComponent(target string) (source, plugin, component string) {
	source, rest := splitTarget(target) // source/plugin
	plugin = rest
	if i := strings.IndexByte(rest, ':'); i >= 0 {
		plugin = rest[:i]
		component = rest[i+1:]
	}
	return source, plugin, component
}

func agentIDs(agents []*agent.Agent) []string {
	out := make([]string, 0, len(agents))
	for _, a := range agents {
		out = append(out, string(a.ID))
	}
	return out
}

func toAgentIDs(in []string) []agent.ID {
	out := make([]agent.ID, 0, len(in))
	for _, s := range in {
		out = append(out, agent.ID(s))
	}
	return out
}

// allComponents returns every installable component of a plugin, in a stable
// order (skills, commands, then MCP servers). Used by --yes to install all.
func allComponents(plugin *model.Plugin) []model.Component {
	var out []model.Component
	out = append(out, plugin.Skills...)
	out = append(out, plugin.Commands...)
	for _, m := range plugin.MCPServers {
		out = append(out, model.Component{Type: model.ComponentMCP, Name: m.Name})
	}
	return out
}

// restorePinned re-fetches a pinned source's exact commit when its cache entry
// is gone (a cleaned cache, a new machine with a copied registry). It fetches
// the recorded sha, not the ref, so a moved branch cannot change what an
// install of this pin gets.
func restorePinned(cmd *cobra.Command, a *app, src *model.Source) error {
	if _, err := os.Stat(src.LocalDir); err == nil {
		return nil
	}
	unlock, err := state.LockCache(a.paths.CacheDir, src.ID, false)
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := os.Stat(src.LocalDir); err == nil {
		return nil // another process restored it while we waited
	}
	cmd.PrintErrf("Fetching %s at %s (cache entry missing)\n", install.FetchBase(src), src.ResolvedSHA)
	_, dir, err := fetchr.FetchPinned(filepath.Dir(src.LocalDir), src.ID, install.FetchBase(src), src.ResolvedSHA)
	if err != nil {
		return err
	}
	if dir != src.LocalDir {
		return fmt.Errorf("restored %s into %s, but the registry expects %s", src.ID, dir, src.LocalDir)
	}
	return nil
}

// installReport is the --json payload for `equipr install`, at both scopes. It
// is a caller's audit trail: one entry per agent x component, saying what was
// placed where, from which commit, and with what content hash.
type installReport struct {
	Scope string `json:"scope"`
	// Root is the project root (project scope only).
	Root      string         `json:"root,omitempty"`
	Installed []installEntry `json:"installed"`
	Skipped   []installEntry `json:"skipped"`
	// GitExclude is set when this run wrote the root's info/exclude block.
	GitExclude *gitExcludeReport `json:"git_exclude,omitempty"`
}

type installEntry struct {
	Source    string              `json:"source"`
	Plugin    string              `json:"plugin"`
	Component string              `json:"component"`
	Kind      model.ComponentType `json:"kind"`
	Agent     string              `json:"agent"`
	// Target is relative to root at project scope, absolute at user scope.
	Target        string `json:"target"`
	Mechanism     string `json:"mechanism"`
	PluginVersion string `json:"plugin_version"`
	Ref           string `json:"ref"`
	ResolvedSHA   string `json:"resolved_sha"`
	// ContentHash is the recorded hash of the installed content, in equipr's
	// tagged form ("t1:<sha256 hex>", a path-aware tree hash).
	ContentHash string `json:"content_hash"`
	// Result is installed, unchanged, overwritten, or skipped.
	Result string `json:"result"`
	// Reason says why a skipped entry was skipped.
	Reason string `json:"reason,omitempty"`
}

func buildInstallReport(scope agent.Scope, src *model.Source, plugin *model.Plugin, res *install.Result,
	exclude *gitExcludeReport) installReport {
	rep := installReport{
		Scope:      string(scope.Kind),
		Installed:  []installEntry{},
		Skipped:    []installEntry{},
		GitExclude: exclude,
	}
	if scope.IsProject() {
		rep.Root = scope.Base
	}
	for _, o := range res.Outcomes {
		e := installEntry{
			Source:        src.ID,
			Plugin:        plugin.Name,
			Component:     o.Component.Name,
			Kind:          o.Component.Type,
			Agent:         string(o.Agent),
			Target:        install.RelTarget(scope, o.Target),
			PluginVersion: plugin.Version,
			Ref:           src.Ref,
			Result:        string(o.Result),
			Reason:        o.Reason,
		}
		if r := o.Record; r != nil {
			e.Mechanism, e.ContentHash = r.Mechanism, r.Hash
			if o.Result == install.OutcomeSkipped {
				e.ResolvedSHA = r.ResolvedSHA
			} else {
				e.ResolvedSHA = src.ResolvedSHA
			}
		}
		if o.Result == install.OutcomeSkipped {
			rep.Skipped = append(rep.Skipped, e)
		} else {
			rep.Installed = append(rep.Installed, e)
		}
	}
	return rep
}
