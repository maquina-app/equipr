package fetchr

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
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
