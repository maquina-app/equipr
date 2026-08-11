// Package ui provides the small interactive prompts equipr uses (spec: no TUI,
// flag-driven CLI with small inline prompts only). It wraps charmbracelet/huh.
package ui

import (
	"sort"

	"github.com/charmbracelet/huh"
	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/model"
)

// SelectAgents prompts the user to pick which detected agents to install into.
func SelectAgents(agents []*agent.Agent) ([]*agent.Agent, error) {
	labels := make([]string, 0, len(agents))
	for _, a := range agents {
		labels = append(labels, string(a.ID))
	}
	sort.Strings(labels)

	var picked []string
	err := huh.NewMultiSelect[string]().
		Title("Install into which agents?").
		Description("Only detected agents are shown; space toggles, enter confirms").
		Options(allSelected(labels)...).
		Value(&picked).
		Run()
	if err != nil {
		return nil, err
	}
	byID := map[string]*agent.Agent{}
	for _, a := range agents {
		byID[string(a.ID)] = a
	}
	var out []*agent.Agent
	for _, id := range picked {
		out = append(out, byID[id])
	}
	return out, nil
}

// allSelected builds multi-select options with every entry pre-checked. huh
// toggles an option with space and submits with enter, so an empty default
// turns the common case — "install the thing I just named" — into a silent
// no-op: the user presses enter, nothing is selected, and nothing installs.
func allSelected(labels []string) []huh.Option[string] {
	opts := huh.NewOptions(labels...)
	for i := range opts {
		opts[i] = opts[i].Selected(true)
	}
	return opts
}

// SelectComponents prompts the user to pick which components of a plugin to
// install. Returns nil if none selected.
func SelectComponents(plugin *model.Plugin) ([]model.Component, error) {
	type opt struct {
		label string
		comp  model.Component
	}
	var opts []opt
	for _, c := range plugin.Skills {
		opts = append(opts, opt{label: "skill " + c.Name, comp: c})
	}
	for _, c := range plugin.Commands {
		opts = append(opts, opt{label: "command " + c.Name, comp: c})
	}
	for _, m := range plugin.MCPServers {
		opts = append(opts, opt{label: "mcp " + m.Name, comp: model.Component{
			Type: model.ComponentMCP, Name: m.Name, Path: "",
		}})
	}
	if len(opts) == 0 {
		return nil, nil
	}

	labels := make([]string, 0, len(opts))
	for _, o := range opts {
		labels = append(labels, o.label)
	}
	var picked []string
	err := huh.NewMultiSelect[string]().
		Title("Select components to install").
		Description("All are selected; space toggles, enter confirms").
		Options(allSelected(labels)...).
		Value(&picked).
		Run()
	if err != nil {
		return nil, err
	}
	pickedSet := map[string]bool{}
	for _, p := range picked {
		pickedSet[p] = true
	}
	var out []model.Component
	for _, o := range opts {
		if pickedSet[o.label] {
			out = append(out, o.comp)
		}
	}
	return out, nil
}

// ConfirmOverwrite asks the user whether to overwrite a locally-modified
// installed target (spec §10.3 --on-conflict=prompt). Returns true to overwrite.
func ConfirmOverwrite(label string) (bool, error) {
	var confirmed bool
	c := huh.NewConfirm().
		Title("Overwrite locally-modified file?").
		Value(&confirmed)
	if label != "" {
		c = c.Description(label)
	}
	if err := c.Run(); err != nil {
		return false, err
	}
	return confirmed, nil
}
