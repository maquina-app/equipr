// Package fetchr fetches plugin sources (spec §8). Git operations shell out to
// the system git binary via os/exec so that the user's existing credential
// helpers, SSH agent, and .gitconfig URL rewrites are inherited. npm/archive
// sourcing is added in later phases.
package fetchr

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// GitClone clones url into dest and returns the resolved HEAD SHA. dest must
// not already exist (the caller creates a fresh directory).
func GitClone(url, dest string) (string, error) {
	cmd := exec.Command("git", "clone", "--depth", "1", url, dest)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("git clone %s: %w: %s", url, err, strings.TrimSpace(string(out)))
	}
	return GitHeadSHA(dest)
}

// GitPull updates an existing clone at dest to the remote HEAD and returns the
// new SHA. It is a no-op if the tree is already up to date.
func GitPull(dest string) (string, error) {
	cmd := exec.Command("git", "-C", dest, "pull", "--ff-only")
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("git pull %s: %w: %s", dest, err, strings.TrimSpace(string(out)))
	}
	return GitHeadSHA(dest)
}

// GitHeadSHA returns the current commit SHA at dest.
func GitHeadSHA(dest string) (string, error) {
	cmd := exec.Command("git", "-C", dest, "rev-parse", "HEAD")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git rev-parse HEAD in %s: %w", dest, err)
	}
	sha := strings.TrimSpace(string(out))
	if sha == "" {
		return "", errors.New("git rev-parse returned empty SHA")
	}
	return sha, nil
}
