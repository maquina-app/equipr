// Command equipr is a CLI for equipping coding agents with skills, commands,
// and MCP servers. See docs/equipr-build-brief.md for the spec.
package main

import (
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

// stubbed returns a command placeholder for a phase not yet implemented.
func stubbed(name string) *cobra.Command {
	return &cobra.Command{
		Use:   name,
		Short: "not implemented yet",
		Args:  cobra.ArbitraryArgs,
		Run: func(cmd *cobra.Command, args []string) {
			cmd.PrintErrf("%s: not implemented\n", name)
			os.Exit(1)
		},
	}
}

func newInstallCmd() *cobra.Command   { return stubbed("install") }
func newUpdateCmd() *cobra.Command    { return stubbed("update") }
func newRemoveCmd() *cobra.Command    { return stubbed("remove") }
func newUninstallCmd() *cobra.Command { return stubbed("uninstall") }
func newDoctorCmd() *cobra.Command    { return stubbed("doctor") }
func newStatusCmd() *cobra.Command    { return stubbed("status") }

func main() {
	if err := newRootCmd().Execute(); err != nil {
		os.Exit(1)
	}
}
