// npm sourcing (spec §8): fetch a package by shelling out to `npm pack` so the
// user's existing registry/auth config is inherited, then extract the tarball
// into a source cache dir.
package fetchr

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// npmSubprocessTimeout bounds `npm pack`. The git fetcher has the same
// bound: a hung pack (dead registry, waiting prompt) would otherwise stall
// the CLI while the equipr lock is held.
const npmSubprocessTimeout = 10 * time.Minute

// NpmPack fetches the npm package spec (a name like "pkg", "pkg@1.2.3",
// "@scope/pkg", an explicit "npm:<spec>", or a local directory path) into dest
// by running `npm pack` and extracting the resulting tarball. If the pack
// fails, dest is left untouched so a failed re-fetch during `update` can fall
// back to existing content.
func NpmPack(spec, dest string) error {
	work, err := os.MkdirTemp("", "equipr-npm-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	ctx, cancel := context.WithTimeout(context.Background(), npmSubprocessTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "npm", "pack", strings.TrimPrefix(spec, "npm:"), "--json", "--pack-destination", work)
	cmd.WaitDelay = subprocessWaitDelay // npm's own children (prepack scripts) can outlive the kill
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("npm pack %s: %w: %s", spec, err, strings.TrimSpace(string(out)))
	}

	// `npm pack --json` prints an array of { name, version, filename }.
	var results []struct {
		Filename string `json:"filename"`
	}
	tarball := ""
	if err := json.Unmarshal(out, &results); err == nil && len(results) > 0 {
		tarball = filepath.Join(work, results[0].Filename)
	} else {
		// Fall back to a lone *.tgz in the work dir.
		if matches, _ := filepath.Glob(filepath.Join(work, "*.tgz")); len(matches) == 1 {
			tarball = matches[0]
		}
	}
	if tarball == "" {
		return fmt.Errorf("npm pack %s: no tarball produced", spec)
	}
	if _, err := os.Stat(tarball); err != nil {
		return fmt.Errorf("npm pack %s: tarball %s: %w", spec, tarball, err)
	}

	// Extract into a sibling staging dir first, then swap — see
	// ArchiveDownload for why the previous content must survive any failure.
	staged, err := stagedDirFor(dest)
	if err != nil {
		return err
	}
	if err := extractTarGz(tarball, staged); err != nil {
		os.RemoveAll(staged)
		return err
	}
	return swapStaged(dest, staged)
}
