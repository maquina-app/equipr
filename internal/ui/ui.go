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
	choices, byLabel := agentChoices(present)

	var picked []string
	err := multiSelect("Install into which agents?",
		"Agents on $PATH are pre-checked; space toggles, enter confirms",
		choices, &picked).Run()
	if err != nil {
		return nil, err
	}
	var out []*agent.Agent
	for _, label := range picked {
		out = append(out, byLabel[label])
	}
	return out, nil
}

// choice is one row of a picker: its label, and whether it starts checked.
type choice struct {
	label   string
	checked bool
}

// multiSelect builds the prompt both pickers use. Kept as one constructor so
// the composition is testable: huh re-derives selection from the bound value,
// so pre-checking is easy to lose in the builder chain, and losing it silently
// turns enter into "install nothing".
func multiSelect(title, description string, choices []choice, picked *[]string) *huh.MultiSelect[string] {
	opts := make([]huh.Option[string], 0, len(choices))
	for _, c := range choices {
		opts = append(opts, huh.NewOption(c.label, c.label).Selected(c.checked))
	}
	return huh.NewMultiSelect[string]().
		Title(title).
		Description(description).
		Options(opts...).
		Value(picked)
}

// agentChoices builds the agent picker's rows, pre-checking only agents whose
// binary is on $PATH. A config dir alone often means the agent was uninstalled
// and left its directory behind, and pressing enter should not push skills into
// a directory nothing reads — but the config-only agent is still listed, since
// an agent installed outside $PATH is a real case.
//
// If nothing is on $PATH there is nothing to prefer, so everything is checked:
// a picker with no checked rows makes enter a silent no-op, which is the bug
// pre-checking exists to prevent.
func agentChoices(present []agent.Presence) ([]choice, map[string]*agent.Agent) {
	anyInstalled := false
	for _, p := range present {
		if p.BinaryPath != "" {
			anyInstalled = true
			break
		}
	}
	choices := make([]choice, 0, len(present))
	byLabel := make(map[string]*agent.Agent, len(present))
	for _, p := range present {
		label := fmt.Sprintf("%s (%s)", p.Agent.ID, p.Evidence())
		choices = append(choices, choice{label: label, checked: !anyInstalled || p.BinaryPath != ""})
		byLabel[label] = p.Agent
	}
	return choices, byLabel
}

// allChecked marks every label as pre-checked. huh toggles with space and
// submits with enter, so a picker with nothing checked turns the common case —
// "install the thing I just named" — into a silent no-op.
func allChecked(labels []string) []choice {
	out := make([]choice, 0, len(labels))
	for _, l := range labels {
		out = append(out, choice{label: l, checked: true})
	}
	return out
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
		allChecked(labels), &picked).Run()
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
