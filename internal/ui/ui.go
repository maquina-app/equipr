// Package ui provides the small interactive prompts equipr uses (spec: no TUI,
// flag-driven CLI with small inline prompts only). It wraps charmbracelet/huh.
package ui

import (
	"fmt"

	"github.com/charmbracelet/huh"
	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/model"
)

// SelectAgents prompts the user to pick which present agents to install into.
// Each option is labelled with the evidence that put it on the list — whether
// the agent is configured under $HOME, on $PATH, or both — so an unexpected
// entry (or absentee) is explainable without a second command.
func SelectAgents(present []agent.Presence) ([]*agent.Agent, error) {
	labels := make([]string, 0, len(present))
	byLabel := make(map[string]*agent.Agent, len(present))
	for _, p := range present {
		label := fmt.Sprintf("%s (%s)", p.Agent.ID, p.Evidence())
		labels = append(labels, label)
		byLabel[label] = p.Agent
	}

	var picked []string
	err := multiSelect("Install into which agents?",
		"Installed or configured agents only; space toggles, enter confirms",
		labels, &picked).Run()
	if err != nil {
		return nil, err
	}
	var out []*agent.Agent
	for _, label := range picked {
		out = append(out, byLabel[label])
	}
	return out, nil
}

// multiSelect builds the prompt both pickers use, with every option
// pre-checked. Kept as one constructor so the composition is testable: the
// pre-checking is easy to lose in the builder chain, and losing it silently
// turns enter into "install nothing".
func multiSelect(title, description string, labels []string, picked *[]string) *huh.MultiSelect[string] {
	return huh.NewMultiSelect[string]().
		Title(title).
		Description(description).
		Options(allSelected(labels)...).
		Value(picked)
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
	err := multiSelect("Select components to install",
		"All are selected; space toggles, enter confirms",
		labels, &picked).Run()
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
