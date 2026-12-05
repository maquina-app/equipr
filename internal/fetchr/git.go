// Package fetchr fetches plugin sources (spec §8). Git operations shell out to
// the system git binary via os/exec so that the user's existing credential
// helpers, SSH agent, and .gitconfig URL rewrites are inherited. npm/archive
// sourcing is added in later phases.
package fetchr

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// gitSubprocessTimeout bounds every git invocation. equipr shells out so the
// user's credential helpers and SSH agent keep working; without a bound a
// git waiting on something that will never answer (a dead remote, a credential
// prompt into a closed pipe) stalls the CLI while it holds the equipr lock,
// and every later command hangs behind it. The HTTP fetcher has the same 10
// minute bound.
var gitSubprocessTimeout = 10 * time.Minute // a var so tests can shorten it

// subprocessWaitDelay bounds how long a git or npm call may keep equipr
// waiting after its deadline kills the process. Killing git does not kill its
// children (git-remote-https, ssh, hooks), and CombinedOutput/Output wait
// until every holder of the output pipe exits — so without WaitDelay the
// deadline only stops git itself while equipr keeps blocking on a child that
// may never exit. A var so tests can shorten it.
var subprocessWaitDelay = 5 * time.Second

// gitCommand builds a git invocation that inherits the user environment (nil
// Env means inherit) with two guardrails appended: terminal prompting is
// disabled — a credentials prompt is a hang in a CLI that holds a lock — and
// the call is bounded by gitSubprocessTimeout plus subprocessWaitDelay.
// Credential helpers, .gitconfig URL rewrites, and SSH agents are unaffected.
func gitCommand(ctx context.Context, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, "git", args...)
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	c.WaitDelay = subprocessWaitDelay
	return c
}

// GitClone clones url into dest and returns the resolved HEAD SHA. dest must
// not already exist (the caller creates a fresh directory).
func GitClone(url, dest string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitSubprocessTimeout)
	defer cancel()
	cmd := gitCommand(ctx, "clone", "--depth", "1", url, dest)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("git clone %s: %w: %s", url, err, strings.TrimSpace(string(out)))
	}
	return GitHeadSHA(dest)
}

// GitPull updates an existing clone at dest to the remote HEAD and returns the
// new SHA. It is a no-op if the tree is already up to date.
func GitPull(dest string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitSubprocessTimeout)
	defer cancel()
	cmd := gitCommand(ctx, "-C", dest, "pull", "--ff-only")
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("git pull %s: %w: %s", dest, err, strings.TrimSpace(string(out)))
	}
	return GitHeadSHA(dest)
}

// GitHeadSHA returns the current commit SHA at dest.
func GitHeadSHA(dest string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitSubprocessTimeout)
	defer cancel()
	cmd := gitCommand(ctx, "-C", dest, "rev-parse", "HEAD")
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
	ctx, cancel := context.WithTimeout(context.Background(), gitSubprocessTimeout)
	defer cancel()
	for _, cand := range []string{"refs/remotes/origin/" + ref, "refs/heads/" + ref, "refs/tags/" + ref} {
		cmd := gitCommand(ctx, "-C", dir, "rev-parse", "--verify", "--quiet", cand)
		if err := cmd.Run(); err == nil {
			return true
		}
	}
	return false
}

// GitDefaultBranch returns the branch name HEAD points at in the clone at dir,
// or "" if it cannot be determined. Used only to make an error message concrete.
func GitDefaultBranch(dir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), gitSubprocessTimeout)
	defer cancel()
	cmd := gitCommand(ctx, "-C", dir, "rev-parse", "--abbrev-ref", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	if b := strings.TrimSpace(string(out)); b != "HEAD" {
		return b
	}
	return ""
}

// shaRef matches a full or abbreviated commit sha.
var shaRef = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// IsSHA reports whether ref looks like a commit sha rather than a name.
func IsSHA(ref string) bool { return shaRef.MatchString(ref) }

// GitLsRemote returns the commit a branch or tag named ref points at on url,
// or "" when url has no such branch or tag (a sha, or a deleted ref). An
// annotated tag resolves to the commit it tags, not the tag object.
func GitLsRemote(url, ref string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitSubprocessTimeout)
	defer cancel()
	cmd := gitCommand(ctx, "ls-remote", url, "refs/heads/"+ref, "refs/tags/"+ref, "refs/tags/"+ref+"^{}")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git ls-remote %s %s: %w: %s", url, ref, err, strings.TrimSpace(string(out)))
	}
	found := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 {
			found[f[1]] = f[0]
		}
	}
	for _, k := range []string{"refs/heads/" + ref, "refs/tags/" + ref + "^{}", "refs/tags/" + ref} {
		if sha := found[k]; sha != "" {
			return sha, nil
		}
	}
	return "", nil
}

// GitFetchRef fetches ref (a branch, tag, or commit sha) of url into dest,
// which must not exist, and returns the commit checked out. It tries the
// cheapest form first: a shallow single-branch clone works for branches and
// tags; a shallow fetch of the sha works where the server allows it; a full
// clone plus checkout works everywhere else (an abbreviated sha, or a server
// that refuses to serve unadvertised commits).
func GitFetchRef(url, ref, dest string) (string, error) {
	attempts := [][][]string{
		{{"clone", "-q", "--depth", "1", "--branch", ref, "--single-branch", url, dest}},
		{{"init", "-q", dest}, {"-C", dest, "fetch", "-q", "--depth", "1", url, ref},
			{"-C", dest, "-c", "advice.detachedHead=false", "checkout", "-q", "--detach", "FETCH_HEAD"}},
		{{"clone", "-q", url, dest}, {"-C", dest, "-c", "advice.detachedHead=false", "checkout", "-q", "--detach", ref}},
	}
	// One deadline covers every attempt: a remote that hangs the first form
	// would hang the others too, and the run holds the cache lock throughout.
	ctx, cancel := context.WithTimeout(context.Background(), gitSubprocessTimeout)
	defer cancel()
	var last error
	for _, steps := range attempts {
		os.RemoveAll(dest)
		last = nil
		for _, args := range steps {
			cmd := gitCommand(ctx, args...)
			if out, err := cmd.CombinedOutput(); err != nil {
				last = fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
				break
			}
		}
		if last == nil {
			return GitHeadSHA(dest)
		}
	}
	os.RemoveAll(dest)
	return "", fmt.Errorf("fetch %s at %q: %w", url, ref, last)
}

// PinnedDir is where a pinned source's tree lives in the cache:
// <sourcesDir>/<id>@<sha12>. Keying by commit makes every pinned tree
// immutable — a moved branch or a repin fetches into a new directory — so an
// install that copied from (or still points at) an older commit is never
// changed underneath.
func PinnedDir(sourcesDir, id, sha string) string {
	short := sha
	if len(short) > 12 {
		short = short[:12]
	}
	return filepath.Join(sourcesDir, id+"@"+short)
}

// FetchPinned fetches ref of url into the cache entry for the commit it
// resolves to, and returns that commit and directory. When the entry already
// exists it is reused as-is. The fetch goes to a temp dir that is renamed into
// place, so a reader never sees a half-written tree.
func FetchPinned(sourcesDir, id, url, ref string) (sha, dir string, err error) {
	if err := os.MkdirAll(sourcesDir, 0o755); err != nil {
		return "", "", err
	}
	tmp, err := os.MkdirTemp(sourcesDir, ".fetch-"+id+"-")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(tmp)
	tree := filepath.Join(tmp, "tree")
	sha, err = GitFetchRef(url, ref, tree)
	if err != nil {
		return "", "", err
	}
	dir = PinnedDir(sourcesDir, id, sha)
	if _, err := os.Stat(dir); err == nil {
		return sha, dir, nil
	}
	if err := os.Rename(tree, dir); err != nil {
		return "", "", err
	}
	return sha, dir, nil
}
