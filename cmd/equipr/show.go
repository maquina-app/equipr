package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/maquina-app/equipr/internal/model"
)

// sourceSummary and pluginSummary are the --json payloads for list/show/add.
type sourceSummary struct {
	ID          string           `json:"id"`
	Type        model.SourceType `json:"type"`
	Kind        model.OriginKind `json:"kind,omitempty"`
	Origin      string           `json:"origin,omitempty"`
	Version     string           `json:"version,omitempty"`
	Ref         string           `json:"ref,omitempty"`
	ResolvedSHA string           `json:"resolved_sha,omitempty"`
	PluginCount int              `json:"plugin_count"`
	Plugins     []pluginSummary  `json:"plugins"`
}

type pluginSummary struct {
	Name        string   `json:"name"`
	Version     string   `json:"version,omitempty"`
	Description string   `json:"description,omitempty"`
	Author      string   `json:"author,omitempty"`
	Skills      []string `json:"skills,omitempty"`
	Commands    []string `json:"commands,omitempty"`
	MCPServers  []string `json:"mcp_servers,omitempty"`
	// Ref and ResolvedSHA are the pin of the plugin's source (show only).
	Ref         string `json:"ref,omitempty"`
	ResolvedSHA string `json:"resolved_sha,omitempty"`
}

func summarizeSource(s *model.Source) sourceSummary {
	out := sourceSummary{
		ID:          s.ID,
		Type:        s.Type,
		Kind:        s.Kind,
		Origin:      s.Origin,
		Version:     s.Version,
		Ref:         s.Ref,
		ResolvedSHA: s.ResolvedSHA,
		PluginCount: len(s.Plugins),
	}
	for _, p := range s.Plugins {
		out.Plugins = append(out.Plugins, summarizePlugin(p))
	}
	return out
}

func summarizePlugin(p *model.Plugin) pluginSummary {
	out := pluginSummary{
		Name:        p.Name,
		Version:     p.Version,
		Description: p.Description,
		Author:      p.Author,
	}
	for _, c := range p.Skills {
		out.Skills = append(out.Skills, c.Name)
	}
	for _, c := range p.Commands {
		out.Commands = append(out.Commands, c.Name)
	}
	for _, m := range p.MCPServers {
		out.MCPServers = append(out.MCPServers, m.Name)
	}
	return out
}

func newShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "show <source-id>[/plugin]",
		Short: "Show details for a source or a specific plugin",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a := newApp()
			sources, err := a.allSources()
			if err != nil {
				return err
			}
			return runShow(cmd, sources, args[0])
		},
	}
	cmd.Flags().Bool("json", false, "output as JSON for scripting")
	return cmd
}

func runShow(cmd *cobra.Command, sources []*model.Source, target string) error {
	sid, pid := splitTarget(target)
	s, err := findSource(sources, sid)
	if err != nil {
		return errNotFound("%v", err)
	}
	if pid == "" {
		return showSource(cmd, s)
	}
	p, err := findPlugin(s, pid)
	if err != nil {
		return errNotFound("%v", err)
	}
	return showPlugin(cmd, s, p)
}

func showSource(cmd *cobra.Command, s *model.Source) error {
	if jsonFlag(cmd) {
		return writeJSON(cmd, map[string]any{"source": summarizeSource(s)})
	}
	outf(cmd, "Source: %s\n", s.ID)
	outf(cmd, "  Type:    %s\n", s.Type)
	outf(cmd, "  Origin:  %s\n", s.Origin)
	if s.Ref != "" {
		outf(cmd, "  Ref:     %s (%s)\n", s.Ref, s.ResolvedSHA)
	}
	outf(cmd, "  Plugins: %d\n", len(s.Plugins))
	for _, p := range s.Plugins {
		outf(cmd, "    - %s (%s)\n", p.Name, p.Version)
	}
	return nil
}

func showPlugin(cmd *cobra.Command, s *model.Source, p *model.Plugin) error {
	if jsonFlag(cmd) {
		ps := summarizePlugin(p)
		ps.Ref, ps.ResolvedSHA = s.Ref, s.ResolvedSHA
		return writeJSON(cmd, map[string]any{"plugin": ps})
	}
	outf(cmd, "Plugin: %s\n", p.Name)
	outf(cmd, "  Version:    %s\n", p.Version)
	if p.Description != "" {
		outf(cmd, "  Description: %s\n", p.Description)
	}
	if p.Author != "" {
		outf(cmd, "  Author:     %s\n", p.Author)
	}
	if len(p.Skills) > 0 {
		outf(cmd, "  Skills (%d):\n", len(p.Skills))
		for _, c := range p.Skills {
			outf(cmd, "    - %s\n", c.Name)
		}
	}
	if len(p.Commands) > 0 {
		outf(cmd, "  Commands (%d):\n", len(p.Commands))
		for _, c := range p.Commands {
			outf(cmd, "    - %s\n", c.Name)
		}
	}
	if len(p.MCPServers) > 0 {
		outf(cmd, "  MCP servers (%d):\n", len(p.MCPServers))
		for _, m := range p.MCPServers {
			outf(cmd, "    - %s\n", m.Name)
		}
	}
	return nil
}

func findSource(sources []*model.Source, id string) (*model.Source, error) {
	for _, s := range sources {
		if s.ID == id {
			return s, nil
		}
	}
	return nil, fmt.Errorf("source %q not found", id)
}

func findPlugin(s *model.Source, name string) (*model.Plugin, error) {
	for _, p := range s.Plugins {
		if p.Name == name {
			return p, nil
		}
	}
	return nil, fmt.Errorf("plugin %q not found in source %q", name, s.ID)
}

// splitTarget splits "source-id/plugin" into (source-id, plugin). Returns the
// whole string as source-id if there's no slash.
func splitTarget(target string) (string, string) {
	for i := 0; i < len(target); i++ {
		if target[i] == '/' {
			return target[:i], target[i+1:]
		}
	}
	return target, ""
}
