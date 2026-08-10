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

// GitRefExists reports whether ref names a branch or tag present in the clone
// at dir. equipr clones shallowly, so only the fetched default branch and the
// tags reachable from it resolve — which is what makes it a reliable test of
// "did this URL name the branch we actually have?".
func GitRefExists(dir, ref string) bool {
	for _, cand := range []string{"refs/remotes/origin/" + ref, "refs/heads/" + ref, "refs/tags/" + ref} {
		cmd := exec.Command("git", "-C", dir, "rev-parse", "--verify", "--quiet", cand)
		if err := cmd.Run(); err == nil {
			return true
		}
	}
	return false
}

// GitDefaultBranch returns the branch name HEAD points at in the clone at dir,
// or "" if it cannot be determined. Used only to make an error message concrete.
func GitDefaultBranch(dir string) string {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	if b := strings.TrimSpace(string(out)); b != "HEAD" {
		return b
	}
	return ""
}
