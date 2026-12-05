package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/install"
	"github.com/maquina-app/equipr/internal/state"
	"github.com/maquina-app/equipr/internal/ui"
	versionpkg "github.com/maquina-app/equipr/internal/version"
)

type updateOptions struct {
	scope      scopeOptions
	dryRun     bool
	onConflict string
}

func newUpdateCmd() *cobra.Command {
	opts := &updateOptions{}
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Re-fetch sources and re-apply every recorded install",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUpdate(cmd, opts)
		},
	}
	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, "report what would change without writing anything")
	cmd.Flags().StringVar(&opts.onConflict, "on-conflict", "prompt",
		"how to handle a locally-modified target: prompt|overwrite|skip|fail")
	cmd.Flags().Bool("json", false, "output as JSON for scripting")
	addScopeFlags(cmd, &opts.scope)
	return cmd
}

func runUpdate(cmd *cobra.Command, opts *updateOptions) error {
	a := newApp()
	home := home()
	scope, err := opts.scope.resolve(cmd, home)
	if err != nil {
		return err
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
		Scope:           scope,
		State:           a.storeFor(scope),
		Sources:         a.sources,
		DryRun:          opts.dryRun,
		Policy:          policy,
		ConfirmConflict: confirm,
		CacheDir:        a.paths.CacheDir,
		LockSources:     sourcesLock(a, scope),
	})
	if err != nil {
		return err
	}

	printUpdateReport(cmd, res, opts.dryRun, scopeArgs(scope))
	return refreshFailure(res)
}

// refreshFailure turns held sources into a non-zero exit (1) once the report
// is out. A source that could not be reloaded no longer aborts the others, but
// a script must still be able to tell that it did not refresh: before held
// sources existed, that run exited 1, and exiting 0 would read as success.
func refreshFailure(res *install.UpdateResult) error {
	held := map[string]bool{}
	for _, c := range res.Changes {
		if c.Kind == install.ChangeRefreshFailed {
			held[c.SourceID] = true
		}
	}
	if len(held) == 0 {
		return nil
	}
	ids := make([]string, 0, len(held))
	for id := range held {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return fmt.Errorf("%d source(s) could not be refreshed and their installs were left unchanged: %s",
		len(ids), strings.Join(ids, ", "))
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
	// Moved is present only when a pinned ref moved (omitted otherwise, so an
	// update of unpinned sources prints what 0.4.0 printed).
	Moved []install.RefMove `json:"moved,omitempty"`
}

// scopeArgs is the flag suffix that makes a suggested command act on the same
// scope as this run. A project-scope record is invisible to a user-scope
// uninstall, so a hint without it fails with "not installed"; the root is
// always spelled out, so the hint works from any directory.
func scopeArgs(scope agent.Scope) string {
	if !scope.IsProject() {
		return ""
	}
	return " --scope project --root " + shellArg(scope.Base)
}

// shellArg single-quotes s unless it is made only of characters no shell
// treats specially, so a pasted hint survives spaces in a project path.
func shellArg(s string) string {
	safe := s != ""
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_./@:+-", r)) {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func printUpdateReport(cmd *cobra.Command, res *install.UpdateResult, dryRun bool, scopeFlags string) {
	if jsonFlag(cmd) {
		counts := map[install.ChangeKind]int{}
		for _, c := range res.Changes {
			counts[c.Kind]++
		}
		out := updateJSON{
			DryRun:  dryRun,
			Changes: res.Changes,
			Counts:  counts,
			Moved:   res.Moved,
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
	outf(cmd, "%s:\n", header)
	for _, m := range res.Moved {
		outf(cmd, "  moved     %s@%s %s -> %s\n", m.SourceID, m.Ref, shortSHA(m.From), shortSHA(m.To))
	}

	counts := map[install.ChangeKind]int{}
	for _, c := range res.Changes {
		counts[c.Kind]++
	}

	// Always show actionable lines first, then a summary.
	for _, c := range res.Changes {
		switch c.Kind {
		case install.ChangeApplied:
			outf(cmd, "  applied   %s/%s %s@%s (%s)\n", c.SourceID, c.Plugin, c.Component, c.Agent, versionChange(c.OldVersion, c.NewVersion))
		case install.ChangeConflict:
			outf(cmd, "  conflict  %s/%s %s@%s overwritten (local change replaced)\n", c.SourceID, c.Plugin, c.Component, c.Agent)
		case install.ChangeConflictSkipped:
			outf(cmd, "  conflict  %s/%s %s@%s left as-is (locally modified)\n", c.SourceID, c.Plugin, c.Component, c.Agent)
		case install.ChangeObsolete:
			outf(cmd, "  obsolete  %s/%s %s@%s no longer in source; record kept — run `equipr uninstall %s/%s:%s%s` to remove it\n", c.SourceID, c.Plugin, c.Component, c.Agent, c.SourceID, c.Plugin, c.Component, scopeFlags)
		case install.ChangeDryRun:
			if c.Conflict {
				outf(cmd, "  would-conflict %s/%s %s@%s (%s) — locally modified; resolved by --on-conflict (default: prompt)\n",
					c.SourceID, c.Plugin, c.Component, c.Agent, versionChange(c.OldVersion, c.NewVersion))
			} else {
				outf(cmd, "  would     %s/%s %s@%s (%s)\n", c.SourceID, c.Plugin, c.Component, c.Agent, versionChange(c.OldVersion, c.NewVersion))
			}
		case install.ChangeRefreshFailed:
			outf(cmd, "  refresh-failed  %s/%s %s@%s %s\n", c.SourceID, c.Plugin, c.Component, c.Agent, c.Err)
		}
	}
	// Surface fetch fallbacks once per affected source: a source processed
	// from its cached copy after a failed fetch is real information, not
	// silence (see the Change.Err field).
	reported := map[string]bool{}
	for _, c := range res.Changes {
		if c.Kind != install.ChangeRefreshFailed && c.Err != "" && !reported[c.SourceID] {
			reported[c.SourceID] = true
			outf(cmd, "  note      %s: %s\n", c.SourceID, c.Err)
		}
	}
	outf(cmd, "  %d up-to-date, %d applied, %d conflict, %d skipped, %d obsolete%s%s\n",
		counts[install.ChangeUpToDate],
		counts[install.ChangeApplied],
		counts[install.ChangeConflict],
		counts[install.ChangeConflictSkipped],
		counts[install.ChangeObsolete],
		dryTail(dryRun, counts[install.ChangeDryRun]),
		refreshFailedTail(counts[install.ChangeRefreshFailed]),
	)
}

func dryTail(dryRun bool, would int) string {
	if !dryRun {
		return ""
	}
	return fmt.Sprintf(", %d would-update", would)
}

// refreshFailedTail adds the held-record count to the summary only when there
// is one, so the line is unchanged for every run without a broken source.
func refreshFailedTail(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(", %d refresh-failed", n)
}

// versionChange renders a version transition, ranking it with semver where both
// sides parse. Per the spec, a comparison failure means "they differ, we cannot
// rank them" rather than an error — hence the bare "changed" label.
func versionChange(oldV, newV string) string {
	o, n := label(oldV), label(newV)
	if oldV == "" || newV == "" || oldV == newV {
		return fmt.Sprintf("%s -> %s", o, n)
	}
	switch versionpkg.Compare(oldV, newV) {
	case versionpkg.Less:
		return fmt.Sprintf("%s -> %s (upgrade)", o, n)
	case versionpkg.Greater:
		return fmt.Sprintf("%s -> %s (downgrade)", o, n)
	case versionpkg.Equal:
		return fmt.Sprintf("%s -> %s", o, n)
	default:
		return fmt.Sprintf("%s -> %s (changed)", o, n)
	}
}

func label(v string) string {
	if v == "" {
		return "?"
	}
	return v
}

// sourcesLock returns the global lock for a project-scope update's registry
// write. A user-scope update already holds it for the whole run.
func sourcesLock(a *app, scope agent.Scope) func() (func(), error) {
	if !scope.IsProject() {
		return nil
	}
	return func() (func(), error) {
		fl, err := a.installs.Lock()
		if err != nil {
			return nil, err
		}
		return func() { fl.Unlock() }, nil
	}
}

func shortSHA(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	if s == "" {
		return "?"
	}
	return s
}
