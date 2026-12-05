package fetchr

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// git runs a git command in dir.
func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func initRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init")
	return dir
}

func TestGitCloneAndHead(t *testing.T) {
	src := initRepo(t)
	if err := os.WriteFile(filepath.Join(src, "f.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, src, "add", ".")
	git(t, src, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", "add file")

	dest := filepath.Join(t.TempDir(), "clone")
	sha, err := GitClone(src, dest)
	if err != nil {
		t.Fatal(err)
	}
	if sha == "" {
		t.Fatal("empty SHA")
	}
	if _, err := os.Stat(filepath.Join(dest, "f.txt")); err != nil {
		t.Fatalf("cloned file missing: %v", err)
	}
	if got, err := GitHeadSHA(dest); err != nil || got != sha {
		t.Fatalf("head = %q (%v), want %q", got, err, sha)
	}
}

func TestGitPullUpdates(t *testing.T) {
	src := initRepo(t)
	dest := filepath.Join(t.TempDir(), "clone")
	if _, err := GitClone(src, dest); err != nil {
		t.Fatal(err)
	}

	// advance the source
	if err := os.WriteFile(filepath.Join(src, "new.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, src, "add", ".")
	git(t, src, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", "add new")

	if _, err := GitPull(dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "new.txt")); err != nil {
		t.Fatalf("pull did not bring new file: %v", err)
	}
}

func TestGitRefExistsAndDefaultBranch(t *testing.T) {
	src := initRepo(t)
	git(t, src, "branch", "feature/x")
	git(t, src, "tag", "v1.0.0")

	dest := filepath.Join(t.TempDir(), "clone")
	if _, err := GitClone(src, dest); err != nil {
		t.Fatalf("clone: %v", err)
	}

	if got := GitDefaultBranch(dest); got != "main" {
		t.Errorf("GitDefaultBranch = %q, want main", got)
	}
	if !GitRefExists(dest, "main") {
		t.Error("GitRefExists(main) = false on a clone of main")
	}
	if GitRefExists(dest, "nope") {
		t.Error("GitRefExists(nope) = true")
	}
	// equipr clones shallow and single-branch, so a sibling branch is absent.
	// That is what lets ResolveTree reject a /tree/<other-branch>/ URL instead
	// of silently resolving it against the default branch's tree.
	if GitRefExists(dest, "feature/x") {
		t.Error("GitRefExists(feature/x) = true; a shallow default-branch clone should not carry it")
	}
}

// Guardrails that keep a hung git from hanging the whole CLI (which also
// holds the equipr lock, so every later command waits silently behind it).
func TestGitCommandEnv(t *testing.T) {
	t.Setenv("EQUIPR_TEST_MARKER", "1")
	cmd := gitCommand(context.Background(), "status")
	var prompt, marker bool
	for _, kv := range cmd.Env {
		if kv == "GIT_TERMINAL_PROMPT=0" {
			prompt = true
		}
		if kv == "EQUIPR_TEST_MARKER=1" {
			marker = true
		}
	}
	if !prompt {
		t.Error("GIT_TERMINAL_PROMPT=0 missing; a credential prompt would hang equipr while it holds the lock")
	}
	if !marker {
		t.Error("user environment not inherited; credential helpers and config rewrites would be lost")
	}
}

// A git invocation that would hang must be killed by the context deadline —
// and must release equipr, which reads output through CombinedOutput exactly
// like this. The hook's `sleep` is a child of git that survives git's kill and
// holds the output pipe; the earlier version of this test used Run() with no
// pipes, so it passed while the production path still blocked for the full
// sleep. Regression for missing WaitDelay.
func TestGitCommandTimesOut(t *testing.T) {
	old := subprocessWaitDelay
	subprocessWaitDelay = 200 * time.Millisecond
	t.Cleanup(func() { subprocessWaitDelay = old })

	repo := initRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "f.txt")
	marker := filepath.Join(repo, "hook-ran")
	hook := filepath.Join(repo, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\ntouch '"+marker+"'\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	cmd := gitCommand(ctx, "-C", repo, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", "x")
	start := time.Now()
	_, err := cmd.CombinedOutput()
	elapsed := time.Since(start)
	if _, statErr := os.Stat(marker); statErr != nil {
		t.Fatal("pre-commit hook never ran; the test is not exercising a hang")
	}
	if err == nil {
		t.Fatal("pre-commit hook that sleeps should time out")
	}
	if elapsed >= 10*time.Second {
		t.Fatalf("CombinedOutput was not released at the deadline (waited %s)", elapsed)
	}
}

// Regression: the pinned-fetch calls added with --ref (ls-remote, and the
// clone/fetch attempts of GitFetchRef) ran bare exec.Command — no deadline, no
// GIT_TERMINAL_PROMPT=0 — so a hung remote stalled `add --ref`/`update` while
// holding the cache lock. A fake git that hangs in a child (the shape of a
// stuck git-remote-https) must be cut off by the deadline.
func TestPinnedFetchCallsAreBounded(t *testing.T) {
	bin := t.TempDir()
	fake := filepath.Join(bin, "git")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nsh -c 'sleep 30'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	oldT, oldW := gitSubprocessTimeout, subprocessWaitDelay
	gitSubprocessTimeout, subprocessWaitDelay = 300*time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { gitSubprocessTimeout, subprocessWaitDelay = oldT, oldW })

	for name, call := range map[string]func() error{
		"GitLsRemote": func() error { _, err := GitLsRemote("https://example.invalid/r.git", "main"); return err },
		"GitFetchRef": func() error {
			_, err := GitFetchRef("https://example.invalid/r.git", "main", filepath.Join(t.TempDir(), "d"))
			return err
		},
	} {
		start := time.Now()
		err := call()
		if elapsed := time.Since(start); elapsed >= 10*time.Second {
			t.Errorf("%s was not cut off at the deadline (waited %s)", name, elapsed)
		}
		if err == nil {
			t.Errorf("%s: a hung git should fail", name)
		}
	}
}
