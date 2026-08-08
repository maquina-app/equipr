// Command equipr is a CLI for equipping coding agents with skills, commands,
// and MCP servers. See docs/equipr-build-brief.md for the spec.
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var version = "dev"
var commit = "dev"
var date = "dev"

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "equipr",
		Short: "Equip your coding agents with skills, commands, and MCP servers",
		Long: "equipr installs skills, commands, and MCP servers from marketplaces\n" +
			"and Agent Plugins sources into Claude Code, Codex CLI, OpenCode, and Pi.\n\n" +
			"Exit codes: 0 ok, 1 error/usage, 2 not found, 3 conflict, 4 environment,\n" +
			"5 doctor found issues. See the README for details.",
		Version: version,
		// We print errors ourselves in main so distinct exit codes are preserved.
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	cmd.PersistentFlags().BoolP("yes", "y", false,
		"assume yes to all prompts (install into all detected agents, install all components, auto-resolve conflicts as overwrite)")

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

func main() {
	if err := newRootCmd().Execute(); err != nil {
		if !silentExit(err) {
			fmt.Fprintf(os.Stderr, "equipr: %s\n", err)
		}
		os.Exit(exitCodeFor(err))
	}
}

// silentExit reports whether err is a code-only exit (no message) — e.g.
// `doctor` found issues and already printed them.
func silentExit(err error) bool {
	var ee *exitError
	if errors.As(err, &ee) {
		return ee.err == nil
	}
	return false
}
