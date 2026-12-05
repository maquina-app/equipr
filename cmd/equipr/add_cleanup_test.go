package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/maquina-app/equipr/internal/source"
)

// makeAPRepoAt builds an AP git repo (root plugin.json) at dir with the given
// plugin name.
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

// cacheDestFor returns the cache dir a source with this origin would use.
func cacheDestFor(t *testing.T, origin string) string {
	t.Helper()
	return filepath.Join(newApp().paths.CacheDir, "sources", source.IDFromOrigin(origin))
}

// Regression: a failed `add` used to leave the fetched (or partially fetched)
// cache dir behind, and the next add with the same derived ID found that dir
// and git-pulled it — surfacing as a cryptic git pull failure (or, with a
// non-git leftover, a bare `git pull: exit 128`) that never mentioned the
// leftover. A fetched tree equipr cannot use must be cleaned up on the way
// out, and a leftover non-git cache dir must be reset by the fetcher.
func TestFailedAddCleansItsCacheDir(t *testing.T) {
	fakeEnv(t)

	// A git repo without an AP or marketplace manifest: fetch succeeds, source
	// detection fails — the exact shape that used to poison the cache.
	origin := filepath.Join(t.TempDir(), "tools")
	if err := os.MkdirAll(origin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(origin, "README.md"), []byte("no manifest here\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, origin, "init", "-q", "-b", "main")
	runGit(t, origin, "add", "-A")
	runGit(t, origin, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", "init")

	if _, err := execute(t, "add", origin); err == nil {
		t.Fatal("add of a manifest-less repo should fail")
	}
	if _, err := os.Stat(cacheDestFor(t, origin)); !os.IsNotExist(err) {
		t.Fatalf("failed add left its cache dir behind: %s", cacheDestFor(t, origin))
	}

	// A leftover junk dir (the poison earlier versions could leave, or leave
	// from a crashed run) no longer turns the next add into a git pull of
	// nothing: the fetcher resets non-git cache dirs and clones fresh.
	dest := cacheDestFor(t, origin)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "junk.txt"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(t.TempDir(), "tools")
	makeAPRepoAt(t, good, "plugin")
	if _, err := execute(t, "add", good); err != nil {
		t.Fatalf("add onto a leftover cache dir should self-heal: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "junk.txt")); !os.IsNotExist(err) {
		t.Errorf("leftover junk survived the fresh add: %s", filepath.Join(dest, "junk.txt"))
	}
}

// Regression: the failed-add cleanup also fired when re-adding an origin that
// was already registered — the normal refresh path. An upstream that broke its
// manifest made the re-add fail, and the cleanup deleted the registered
// source's cache, leaving every symlinked install (opencode, pi) dangling and
// the source unreloadable by update. Only a cache dir the failed add brought
// into being may be removed.
func TestFailedReAddKeepsRegisteredCache(t *testing.T) {
	home := fakeEnv(t)
	origin := makeGitFixture(t)
	if _, err := execute(t, "add", origin); err != nil {
		t.Fatal(err)
	}
	id := source.IDFromOrigin(origin)
	if out, err := execute(t, "install", id+"/demo", "--yes", "-a", "opencode"); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	installed := filepath.Join(home, ".config", "opencode", "skills", "demo", "SKILL.md")
	if _, err := os.Stat(installed); err != nil {
		t.Fatalf("symlinked skill not readable after install: %v", err)
	}

	// Upstream drops its manifest; the re-add (a refresh) must fail...
	runGit(t, origin, "rm", "-q", "plugin.json")
	runGit(t, origin, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", "break")
	if _, err := execute(t, "add", origin); err == nil {
		t.Fatal("re-add of a manifest-less upstream should fail")
	}

	// ...without destroying what the registered source's installs depend on.
	if _, err := os.Stat(cacheDestFor(t, origin)); err != nil {
		t.Fatalf("failed re-add removed the registered source's cache: %v", err)
	}
	if _, err := os.Stat(installed); err != nil {
		t.Fatalf("symlinked install no longer resolves after a failed re-add: %v", err)
	}
}
