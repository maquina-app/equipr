package main

import (
	"github.com/spf13/cobra"

	"github.com/maquina-app/equipr/internal/install"
)

type removeOptions struct {
	purge bool
}

func newRemoveCmd() *cobra.Command {
	opts := &removeOptions{}
	cmd := &cobra.Command{
		Use:   "remove <source-id>",
		Short: "Remove a source from the registry",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRemove(cmd, args[0], opts)
		},
	}
	cmd.Flags().BoolVar(&opts.purge, "purge", false,
		"also drop the source's install records, remove installed files, and delete its cache clone")
	cmd.Flags().Bool("json", false, "output as JSON for scripting")
	return cmd
}

func runRemove(cmd *cobra.Command, sourceID string, opts *removeOptions) error {
	a := newApp()
	home := home()
	if home == "" {
		return errEnv("HOME is not set")
	}
	res, err := install.RemoveSource(install.RemoveParams{
		Home:     home,
		State:    a.installs,
		Sources:  a.sources,
		SourceID: sourceID,
		Purge:    opts.purge,
	})
	if err != nil {
		return err
	}
	if jsonFlag(cmd) {
		return writeJSON(cmd, map[string]any{
			"removed_source":  summarizeSource(res.RemovedSource),
			"purge":           opts.purge,
			"dropped_records": len(res.DroppedRecords),
		})
	}
	outf(cmd, "Removed source %s (%s)\n", res.RemovedSource.ID, res.RemovedSource.Type)
	if opts.purge {
		outf(cmd, "  dropped %d install record(s)\n", len(res.DroppedRecords))
	} else {
		outf(cmd, "  %d install record(s) for this source remain (orphaned); run `equipr doctor` to flag them\n",
			len(res.DroppedRecords)+countForSource(a, sourceID))
	}
	return nil
}

// countForSource returns how many install records reference sourceID (used to
// tell the user how many records a non-purge remove leaves orphaned).
func countForSource(a *app, sourceID string) int {
	recs, err := a.installs.Load()
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range recs {
		if r.SourceID == sourceID {
			n++
		}
	}
	return n
}
