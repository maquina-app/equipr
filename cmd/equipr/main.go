// Command equipr is a CLI for equipping coding agents with skills, commands,
// and MCP servers. See docs/equipr-build-brief.md for the spec.
package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var version = "dev"

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "equipr",
		Short: "Equip your coding agents with skills, commands, and MCP servers",
		Long: "equipr installs skills, commands, and MCP servers from marketplaces\n" +
			"and Agent Plugins sources into Claude Code, Codex CLI, OpenCode, and Pi.",
		Version: version,
		SilenceUsage: true,
	}

	cmd.AddCommand(
		newAddCmd(),
		newListCmd(),
		newShowCmd(),
		newInstallCmd(),
		newUpdateCmd(),
		newRemoveCmd(),
		newUninstallCmd(),
		newDoctorCmd(),
		newStatusCmd(),
	)

	return cmd
}

func notImplemented(name string) *cobra.Command {
	return &cobra.Command{
		Use:   name,
		Short: "not implemented yet",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Fprintf(cmd.OutOrStderr(), "%s: not implemented\n", name)
		},
	}
}

func newAddCmd() *cobra.Command       { return notImplemented("add") }
func newListCmd() *cobra.Command      { return notImplemented("list") }
func newShowCmd() *cobra.Command      { return notImplemented("show") }
func newInstallCmd() *cobra.Command   { return notImplemented("install") }
func newUpdateCmd() *cobra.Command    { return notImplemented("update") }
func newRemoveCmd() *cobra.Command    { return notImplemented("remove") }
func newUninstallCmd() *cobra.Command { return notImplemented("uninstall") }
func newDoctorCmd() *cobra.Command    { return notImplemented("doctor") }
func newStatusCmd() *cobra.Command    { return notImplemented("status") }

func main() {
	if err := newRootCmd().Execute(); err != nil {
		os.Exit(1)
	}
}
