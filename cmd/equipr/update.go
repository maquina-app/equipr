package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/maquina-app/equipr/internal/install"
	"github.com/maquina-app/equipr/internal/state"
	"github.com/maquina-app/equipr/internal/ui"
)

type updateOptions struct {
	dryRun     bool
	onConflict string
}

func newUpdateCmd() *cobra.Command {
	opts := &updateOptions{}
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Re-fetch sources and re-apply every recorded install (spec §11)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUpdate(cmd, opts)
		},
	}
	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, "report what would change without writing anything")
	cmd.Flags().StringVar(&opts.onConflict, "on-conflict", "prompt",
		"how to handle a locally-modified target: prompt|overwrite|skip|fail")
	cmd.Flags().Bool("json", false, "output as JSON for scripting")
	return cmd
}

func runUpdate(cmd *cobra.Command, opts *updateOptions) error {
	a := newApp()
	home := home()
	if home == "" {
		return fmt.Errorf("HOME is not set")
	}

	policy := install.ConflictPolicy(opts.onConflict)
	if yesFlag(cmd) && !cmd.Flags().Changed("on-conflict") {
		// --yes assumes yes for the conflict prompt (overwrite local changes).
		policy = install.ConflictOverwrite
	}
	if err := validatePolicy(policy); err != nil {
		return err
	}

	confirm := func(rec *state.InstallRecord) (bool, error) {
		label := fmt.Sprintf("%s/%s (%s) is locally modified — %s", rec.Plugin, rec.Component, rec.Agent, rec.Target)
		return ui.ConfirmOverwrite(label)
	}

	res, err := install.Update(install.UpdateParams{
		Home:            home,
		State:           a.installs,
		Sources:         a.sources,
		DryRun:          opts.dryRun,
		Policy:          policy,
		ConfirmConflict: confirm,
	})
	if err != nil {
		return err
	}

	printUpdateReport(cmd, res, opts.dryRun)
	return nil
}

func validatePolicy(p install.ConflictPolicy) error {
	switch p {
	case install.ConflictPrompt, install.ConflictOverwrite, install.ConflictSkip, install.ConflictFail:
		return nil
	}
	return fmt.Errorf("invalid --on-conflict %q (want prompt|overwrite|skip|fail)", p)
}

// updateJSON is the --json payload for `equipr update`.
type updateJSON struct {
	DryRun  bool                       `json:"dry_run"`
	Changes []install.Change           `json:"changes"`
	Counts  map[install.ChangeKind]int `json:"counts"`
}

func printUpdateReport(cmd *cobra.Command, res *install.UpdateResult, dryRun bool) {
	if jsonFlag(cmd) {
		counts := map[install.ChangeKind]int{}
		for _, c := range res.Changes {
			counts[c.Kind]++
		}
		out := updateJSON{
			DryRun:  dryRun,
			Changes: res.Changes,
			Counts:  counts,
		}
		if out.Changes == nil {
			out.Changes = []install.Change{}
		}
		if err := writeJSON(cmd, out); err != nil {
			_ = err
		}
		return
	}
	header := "Updated"
	if dryRun {
		header = "Dry run (nothing written)"
	}
	cmd.Printf("%s:\n", header)

	counts := map[install.ChangeKind]int{}
	for _, c := range res.Changes {
		counts[c.Kind]++
	}

	// Always show actionable lines first, then a summary.
	for _, c := range res.Changes {
		switch c.Kind {
		case install.ChangeApplied:
			cmd.Printf("  applied   %s/%s %s@%s (%s -> %s)\n", c.SourceID, c.Plugin, c.Component, c.Agent, old(c.OldVersion), new(c.NewVersion))
		case install.ChangeConflict:
			cmd.Printf("  conflict  %s/%s %s@%s overwritten (local change replaced)\n", c.SourceID, c.Plugin, c.Component, c.Agent)
		case install.ChangeConflictSkipped:
			cmd.Printf("  conflict  %s/%s %s@%s left as-is (locally modified)\n", c.SourceID, c.Plugin, c.Component, c.Agent)
		case install.ChangeObsolete:
			cmd.Printf("  obsolete  %s/%s %s@%s no longer in source; record dropped\n", c.SourceID, c.Plugin, c.Component, c.Agent)
		case install.ChangeDryRun:
			cmd.Printf("  would     %s/%s %s@%s (%s -> %s)\n", c.SourceID, c.Plugin, c.Component, c.Agent, old(c.OldVersion), new(c.NewVersion))
		}
	}
	cmd.Printf("  %d up-to-date, %d applied, %d conflict, %d skipped, %d obsolete%s\n",
		counts[install.ChangeUpToDate],
		counts[install.ChangeApplied],
		counts[install.ChangeConflict],
		counts[install.ChangeConflictSkipped],
		counts[install.ChangeObsolete],
		dryTail(dryRun, counts[install.ChangeDryRun]),
	)
}

func dryTail(dryRun bool, would int) string {
	if !dryRun {
		return ""
	}
	return fmt.Sprintf(", %d would-update", would)
}

func old(v string) string { return label(v) }
func new(v string) string { return label(v) }

func label(v string) string {
	if v == "" {
		return "?"
	}
	return v
}
