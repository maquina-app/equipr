package fetchr

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/maquina-app/equipr/internal/model"
)

// gitDir runs a git command in dir with a clean git config.
func gitDir(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// Regression: Fetch treated any existing dest as a pullable git repo, so a
// leftover non-git cache dir (from a failed add, or a crash) surfaced as a
// cryptic `git pull: exit 128` on the next add. The fetcher must recognize a
// non-git cache dir, reset it, and clone fresh.
func TestFetchResetsNonGitDest(t *testing.T) {
	remote := t.TempDir()
	if err := os.WriteFile(filepath.Join(remote, "plugin.json"),
		[]byte(`{"name":"demo","version":"1.0.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	gitDir(t, remote, "init", "-q", "-b", "main")
	gitDir(t, remote, "add", "-A")
	gitDir(t, remote, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", "init")

	dest := filepath.Join(t.TempDir(), "sources", "demo")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "junk.txt"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Fetch(model.OriginGit, remote, dest); err != nil {
		t.Fatalf("fetch onto a non-git leftover: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "junk.txt")); !os.IsNotExist(err) {
		t.Errorf("leftover junk survived the fetch: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "plugin.json")); err != nil {
		t.Errorf("fresh content missing after reset: %v", err)
	}
}
