package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// makeAPRepoAt builds an AP git repo (root plugin.json) at dir with the given
// plugin name, so two different directories can share a final path segment.
func makeAPRepoAt(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"),
		[]byte(`{"name":"`+name+`","version":"1.0.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "init", "-q", "-b", "main")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", "init")
}

// Regression: IDFromOrigin takes the origin's final path segment, so adding
// .../B/tools after .../A/tools used to git-pull A's existing cache dir and
// register origin B against A's content — the registry silently lied, and the
// colliding repo was never fetched at all. The second add must instead fail
// with the documented conflict code and leave the registry untouched.
func TestAddRefusesCollidingSourceIDs(t *testing.T) {
	fakeEnv(t)
	dirA := filepath.Join(t.TempDir(), "one", "tools")
	makeAPRepoAt(t, dirA, "plugin-A")
	dirB := filepath.Join(t.TempDir(), "two", "tools")
	makeAPRepoAt(t, dirB, "plugin-B")

	if _, err := execute(t, "add", dirA); err != nil {
		t.Fatalf("first add: %v", err)
	}
	_, err := execute(t, "add", dirB)
	if err == nil {
		t.Fatal("colliding add succeeded; the registry would now lie")
	}
	if got := exitCodeFor(err); got != ExitConflict {
		t.Fatalf("colliding add exit code = %d, want %d (err %v)", got, ExitConflict, err)
	}
	if !strings.Contains(err.Error(), "already belongs to origin") {
		t.Errorf("colliding add error should name the collision, got: %v", err)
	}

	// The registry still holds exactly the first source, untouched.
	a := newApp()
	list, err := a.sources.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Origin != dirA {
		t.Fatalf("registry after collision = %+v, want only source %q", list, dirA)
	}

	// Re-adding the same origin stays a refresh, not a conflict.
	if _, err := execute(t, "add", dirA); err != nil {
		t.Fatalf("re-add of the same origin should refresh: %v", err)
	}
}
