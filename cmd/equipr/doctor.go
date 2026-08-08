package main

import (
	"github.com/spf13/cobra"

	"github.com/maquina-app/equipr/internal/install"
)

func newDoctorCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check install health (broken symlinks, vanished config dirs, orphaned records)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDoctor(cmd)
		},
	}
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
	if len(issues) == 0 {
		cmd.Println("No issues found.")
		return nil
	}
	cmd.Printf("%d issue(s) found:\n", len(issues))
	for _, is := range issues {
		cmd.Printf("  [%s] %s\n", is.Kind, is.Detail)
	}
	return nil
}
