package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maquina-app/equipr/internal/state"
)

// Two installs into different project roots, started together from the same
// pinned source, both succeed: each takes only its own root's lock and a
// shared lock on the cache.
func TestConcurrentProjectInstalls(t *testing.T) {
	fakeEnv(t)
	repo, _ := pinFixture(t)
	if out, err := executeOut(t, "add", repo, "--ref", "v1"); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	roots := make([]string, 4)
	for i := range roots {
		roots[i], _ = filepath.EvalSymlinks(t.TempDir())
	}
	var wg sync.WaitGroup
	errs := make([]error, len(roots))
	outs := make([]string, len(roots))
	for i, root := range roots {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outs[i], errs[i] = executeOut(t, "install", "golden-plugin/golden", "--scope", "project", "--root", root,
				"-a", "claude-code", "--yes", "--json")
		}()
	}
	wg.Wait()
	for i, root := range roots {
		if errs[i] != nil {
			t.Errorf("install %d: %v\n%s", i, errs[i], outs[i])
			continue
		}
		if got := skillBody(t, filepath.Join(root, ".claude", "skills", "demo")); got != "# demo\nv1\n" {
			t.Errorf("root %d content %q", i, got)
		}
		if n := len(projectRecords(t, root)); n != 3 {
			t.Errorf("root %d has %d records", i, n)
		}
	}
}

// An install that cannot get the cache lock (another equipr is fetching that
// source) gives up with exit 4 instead of hanging.
func TestCacheLockTimeout(t *testing.T) {
	fakeEnv(t)
	repo, _ := pinFixture(t)
	if out, err := executeOut(t, "add", repo, "--ref", "v1"); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	old := state.CacheLockTimeout
	state.CacheLockTimeout = 300 * time.Millisecond
	t.Cleanup(func() { state.CacheLockTimeout = old })

	unlock, err := state.LockCache(newApp().paths.CacheDir, "golden-plugin", false)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	root, _ := filepath.EvalSymlinks(t.TempDir())
	start := time.Now()
	_, err = executeOut(t, "install", "golden-plugin/golden", "--scope", "project", "--root", root,
		"-a", "claude-code", "--yes")
	if err == nil || exitCodeFor(err) != ExitEnv || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("want exit 4 timeout, got %v (code %d)", err, exitCodeFor(err))
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %s to give up", d)
	}
}

func TestProjectUpdateFollowsBranchPin(t *testing.T) {
	home := fakeEnv(t)
	repo, _ := pinFixture(t)
	if out, err := executeOut(t, "add", repo, "--ref", "release"); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	root, _ := filepath.EvalSymlinks(t.TempDir())
	if out, err := executeOut(t, "install", "golden-plugin/golden:demo", "--scope", "project", "--root", root,
		"-a", "claude-code", "--yes"); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	runGit(t, repo, "checkout", "-q", "release")
	moved := commitSkill(t, repo, "release-2")
	runGit(t, repo, "checkout", "-q", "main")

	// Before updating, doctor sees nothing wrong: the record matches the pin.
	if out, err := executeOut(t, "doctor", "--scope", "project", "--root", root); err != nil {
		t.Fatalf("doctor before: %v\n%s", err, out)
	}
	out, err := executeOut(t, "update", "--scope", "project", "--root", root, "--yes")
	if err != nil {
		t.Fatalf("update: %v\n%s", err, out)
	}
	if !strings.Contains(out, "moved     golden-plugin@release") {
		t.Errorf("move not reported:\n%s", out)
	}
	if got := skillBody(t, filepath.Join(root, ".claude", "skills", "demo")); got != "# demo\nrelease-2\n" {
		t.Errorf("project install not updated: %q", got)
	}
	if rec := projectRecords(t, root)[0]; rec.ResolvedSHA != moved || filepath.IsAbs(rec.Target) {
		t.Errorf("project record after update: %+v", rec)
	}
	if src := loadSource(t, "golden-plugin"); src.ResolvedSHA != moved {
		t.Errorf("registry not advanced: %s", src.ResolvedSHA)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "demo")); !os.IsNotExist(err) {
		t.Error("project update wrote into user scope")
	}
}

func doctorKinds(t *testing.T, args ...string) (map[string]int, error) {
	t.Helper()
	out, err := executeOut(t, append(args, "--json")...)
	var rep struct {
		Issues []struct{ Kind string } `json:"issues"`
	}
	if jerr := json.Unmarshal([]byte(out), &rep); jerr != nil {
		t.Fatalf("doctor json: %v\n%s", jerr, out)
	}
	kinds := map[string]int{}
	for _, is := range rep.Issues {
		kinds[is.Kind]++
	}
	return kinds, err
}

func TestProjectDoctor(t *testing.T) {
	fakeEnv(t)
	repo, _ := pinFixture(t)
	if out, err := executeOut(t, "add", repo, "--ref", "v1"); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	_, wt := gitProject(t, map[string]string{})
	install := func(extra ...string) {
		t.Helper()
		args := append([]string{"install", "golden-plugin/golden", "--scope", "project", "--root", wt,
			"-a", "claude-code", "--yes"}, extra...)
		if out, err := executeOut(t, args...); err != nil {
			t.Fatalf("install: %v\n%s", err, out)
		}
	}
	doctor := []string{"doctor", "--scope", "project", "--root", wt}

	install()
	if kinds, err := doctorKinds(t, doctor...); err != nil || len(kinds) != 0 {
		t.Fatalf("clean install: %v %v", kinds, err)
	}

	// Missing and modified targets.
	os.RemoveAll(filepath.Join(wt, ".claude", "skills", "deploy"))
	os.WriteFile(filepath.Join(wt, ".claude", "skills", "demo", "SKILL.md"), []byte("edited\n"), 0o644)
	kinds, err := doctorKinds(t, doctor...)
	if kinds["missing-target"] != 1 || kinds["modified-target"] != 1 || exitCodeFor(err) != ExitDoctor {
		t.Errorf("targets: %v (code %d)", kinds, exitCodeFor(err))
	}

	// A repin leaves the project installed from the old commit: sha-mismatch.
	install()
	if out, err := executeOut(t, "add", repo, "--ref", "main"); err != nil {
		t.Fatalf("repin: %v\n%s", err, out)
	}
	kinds, err = doctorKinds(t, doctor...)
	if kinds["sha-mismatch"] != 2 || exitCodeFor(err) != ExitDoctor {
		t.Errorf("sha: %v (code %d)", kinds, exitCodeFor(err))
	}

	// Installed without exclusion: not-excluded, for each target and .equipr/.
	if out, err := executeOut(t, "uninstall", "golden-plugin/golden", "--scope", "project", "--root", wt); err != nil {
		t.Fatalf("uninstall: %v\n%s", err, out)
	}
	// Drop the block uninstall left behind, so nothing is excluded any more.
	exclude := filepath.Join(filepath.Dir(wt), "repo", ".git", "info", "exclude")
	os.WriteFile(exclude, nil, 0o644)
	install("--no-git-exclude")
	kinds, err = doctorKinds(t, doctor...)
	if kinds["not-excluded"] != 4 || exitCodeFor(err) != ExitDoctor {
		t.Errorf("exclusion: %v (code %d)", kinds, exitCodeFor(err))
	}
}
