package main

import (
	"github.com/spf13/cobra"

	"github.com/maquina-app/equipr/internal/install"
)

func newDoctorCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check install health (broken symlinks, vanished config dirs, orphaned records, modified cache)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDoctor(cmd)
		},
	}
	cmd.Flags().Bool("json", false, "output as JSON for scripting")
	return cmd
}

func runDoctor(cmd *cobra.Command) error {
	a := newApp()
	home := home()
	issues, err := install.Doctor(install.DoctorParams{
		Home:    home,
		State:   a.installs,
		Sources: a.sources,
	})
	if err != nil {
		return err
	}
	if jsonFlag(cmd) {
		if issues == nil {
			issues = []install.DoctorIssue{}
		}
		if err := writeJSON(cmd, map[string]any{"issues": issues}); err != nil {
			return err
		}
	} else if len(issues) == 0 {
		cmd.Println("No issues found.")
	} else {
		cmd.Printf("%d issue(s) found:\n", len(issues))
		for _, is := range issues {
			cmd.Printf("  [%s] %s\n", is.Kind, is.Detail)
		}
	}
	// §14: doctor exits non-zero when it found issues.
	if len(issues) > 0 {
		return exitErr(ExitDoctor, nil)
	}
	return nil
}
