package main

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/maquina-app/equipr/internal/model"
)

func newListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list [source-id | source-id/plugin]",
		Short: "List added sources and the plugins inside them",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a := newApp()
			sources, err := a.allSources()
			if err != nil {
				return err
			}
			if len(args) == 1 {
				return runListTarget(cmd, sources, args[0])
			}
			return runListAll(cmd, sources)
		},
	}
	cmd.Flags().BoolP("components", "c", false, "expand each plugin to its skill/command/MCP names")
	cmd.Flags().Bool("json", false, "output as JSON for scripting")
	return cmd
}

// runListTarget resolves the argument as a source, falling back to the
// "source/plugin" form. Typing a plugin at `list` is a natural guess, and
// erroring on it only to name the same thing under `show` is a needless detour,
// so the plugin form prints exactly what `show` prints.
func runListTarget(cmd *cobra.Command, sources []*model.Source, target string) error {
	if _, err := findSource(sources, target); err == nil {
		return runListSource(cmd, sources, target)
	}
	if strings.Contains(target, "/") {
		return runShow(cmd, sources, target)
	}
	return errNotFound("source %q not found", target)
}

func runListAll(cmd *cobra.Command, sources []*model.Source) error {
	if jsonFlag(cmd) {
		out := make([]sourceSummary, 0, len(sources))
		for _, s := range sources {
			out = append(out, summarizeSource(s))
		}
		return writeJSON(cmd, map[string]any{"sources": out})
	}
	if len(sources) == 0 {
		outf(cmd, "No sources added. Run `equipr add <origin>` first.\n")
		return nil
	}
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	for _, s := range sources {
		fmt.Fprintf(w, "%s\t%s\n", pinnedLabel(s), s.Type)
		writePluginRows(w, cmd, s)
	}
	return w.Flush()
}

func runListSource(cmd *cobra.Command, sources []*model.Source, id string) error {
	s, err := findSource(sources, id)
	if err != nil {
		return errNotFound("%v", err)
	}
	if jsonFlag(cmd) {
		return writeJSON(cmd, map[string]any{"source": summarizeSource(s)})
	}
	outf(cmd, "%s (%s)\n", pinnedLabel(s), s.Type)
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	writePluginRows(w, cmd, s)
	return w.Flush()
}

// writePluginRows prints one indented row per plugin — name, version, and what
// it holds — expanding to component names under --components. The counts are
// the point: "1 plugin(s)" said nothing about whether a source was worth
// opening.
func writePluginRows(w *tabwriter.Writer, cmd *cobra.Command, s *model.Source) {
	if len(s.Plugins) == 0 {
		fmt.Fprint(w, "  (no plugins)\n")
		return
	}
	for _, p := range s.Plugins {
		fmt.Fprintf(w, "  %s\t%s\t%s\n", p.Name, p.Version, componentCounts(p))
		if componentsFlag(cmd) {
			for _, c := range allComponents(p) {
				fmt.Fprintf(w, "    %s\t%s\n", componentLabel(c.Type), c.Name)
			}
		}
	}
}

func componentsFlag(cmd *cobra.Command) bool {
	b, _ := cmd.Flags().GetBool("components")
	return b
}

// componentCounts describes a plugin's contents in one phrase, e.g.
// "1 skill, 6 commands".
func componentCounts(p *model.Plugin) string {
	var parts []string
	if n := len(p.Skills); n > 0 {
		parts = append(parts, quantity(n, "skill"))
	}
	if n := len(p.Commands); n > 0 {
		parts = append(parts, quantity(n, "command"))
	}
	if n := len(p.MCPServers); n > 0 {
		parts = append(parts, quantity(n, "MCP server"))
	}
	if len(parts) == 0 {
		return "no components"
	}
	return strings.Join(parts, ", ")
}

func quantity(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func componentLabel(t model.ComponentType) string {
	if t == model.ComponentMCP {
		return "mcp"
	}
	return string(t)
}

// pinnedLabel is a source's ID, followed by "@<ref>" when it is pinned.
func pinnedLabel(s *model.Source) string {
	if s.Ref == "" {
		return s.ID
	}
	return s.ID + "@" + s.Ref
}
