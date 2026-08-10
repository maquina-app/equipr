package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maquina-app/equipr/internal/fetchr"
	"github.com/maquina-app/equipr/internal/source"
)

// makeMultiPluginGitFixture builds a git repo holding two independent Agent
// Plugins packages under plugins/, with no index file of any kind — the layout
// the AP spec produces when an author publishes more than one plugin, and which
// equipr can only address one directory at a time.
func makeMultiPluginGitFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"alpha", "beta"} {
		base := filepath.Join(dir, "plugins", name)
		if err := os.MkdirAll(filepath.Join(base, "skills", name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(base, "plugin.json"),
			[]byte(`{"name":"`+name+`","version":"1.0.0"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(base, "skills", name, "SKILL.md"),
			[]byte("---\nname: "+name+"\ndescription: d\n---\n# "+name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, dir, "init", "-b", "main")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", "v1")
	return dir
}

func TestAddSubpathAddsEachPluginSeparately(t *testing.T) {
	fakeEnv(t)
	fixture := makeMultiPluginGitFixture(t)

	// The repo root is not a plugin, and must still say so clearly.
	if out, err := execute(t, "add", fixture); err == nil {
		t.Fatalf("add of a multi-plugin root succeeded: %s", out)
	}

	for _, name := range []string{"alpha", "beta"} {
		out, err := execute(t, "add", fixture+"#plugins/"+name)
		if err != nil {
			t.Fatalf("add %s: %v\n%s", name, err, out)
		}
		if !strings.Contains(out, name) {
			t.Errorf("add output does not name the plugin %q: %s", name, out)
		}
	}

	sources := readSources(t)
	if len(sources) != 2 {
		t.Fatalf("sources = %d, want 2 (one per plugin, no collision on the repo name)", len(sources))
	}
	for _, s := range sources {
		if s.Subpath == "" {
			t.Errorf("source %q recorded no subpath", s.ID)
		}
		// Origin is recorded as typed so `equipr add <origin>` in an error
		// message reproduces the original request.
		if !strings.Contains(s.Origin, "#plugins/") {
			t.Errorf("source %q origin = %q, want the subpath form as typed", s.ID, s.Origin)
		}
		if len(s.Plugins) != 1 || s.Plugins[0].Name != s.ID {
			t.Fatalf("source %q holds %+v, want exactly its own plugin", s.ID, s.Plugins)
		}
		if s.Plugins[0].SourceDir != "plugins/"+s.ID {
			t.Errorf("SourceDir = %q, want plugins/%s", s.Plugins[0].SourceDir, s.ID)
		}
	}
}

// The payoff: a skill from a subpath source installs into the agent exactly as
// a root-level one does.
func TestInstallFromSubpathSource(t *testing.T) {
	home := fakeEnv(t)
	fixture := makeMultiPluginGitFixture(t)

	if out, err := execute(t, "add", fixture+"#plugins/alpha"); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	if out, err := execute(t, "install", "alpha/alpha", "-a", "claude-code", "--yes"); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}

	installed := filepath.Join(home, ".claude", "skills", "alpha", "SKILL.md")
	body, err := os.ReadFile(installed)
	if err != nil {
		t.Fatalf("skill not installed at %s: %v", installed, err)
	}
	if !strings.Contains(string(body), "name: alpha") {
		t.Errorf("installed the wrong skill: %s", body)
	}
	// beta lives in the same repo but a different plugin; adding alpha must not
	// drag it along.
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "beta")); err == nil {
		t.Error("installing alpha also installed beta from the same repository")
	}
}

// update re-fetches by cloning/pulling the origin. If it passed the raw origin
// to git, the "#plugins/alpha" fragment would make the clone URL invalid — so
// this fails against a version that forgets to strip the subpath.
func TestUpdateKeepsSubpathSource(t *testing.T) {
	home := fakeEnv(t)
	fixture := makeMultiPluginGitFixture(t)

	if out, err := execute(t, "add", fixture+"#plugins/alpha"); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	if out, err := execute(t, "install", "alpha/alpha", "-a", "claude-code", "--yes"); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}

	// Move the upstream plugin forward.
	if err := os.WriteFile(filepath.Join(fixture, "plugins", "alpha", "skills", "alpha", "SKILL.md"),
		[]byte("---\nname: alpha\ndescription: d\n---\n# alpha\nv2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, fixture, "add", "-A")
	runGit(t, fixture, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", "v2")

	if out, err := execute(t, "update", "--yes"); err != nil {
		t.Fatalf("update: %v\n%s", err, out)
	}

	body, err := os.ReadFile(filepath.Join(home, ".claude", "skills", "alpha", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "v2") {
		t.Errorf("update did not propagate the upstream change: %s", body)
	}
	if s := readSources(t); len(s) != 1 || s[0].Subpath != "plugins/alpha" {
		t.Errorf("subpath lost across update: %+v", s)
	}
}

// The /tree/<ref>/<path> form is deliberately http(s)-only: on a local path a
// directory named "tree" is just a directory, and guessing otherwise would
// hijack a legitimate layout. So this exercises the real seam directly —
// parse, clone, then resolve against the clone's actual refs — rather than
// through `add`, which would need a forge URL.
func TestTreeOriginResolvesAgainstRealClone(t *testing.T) {
	fixture := makeMultiPluginGitFixture(t)
	runGit(t, fixture, "branch", "feature/x")

	o, err := source.ParseOrigin("https://github.com/o/r/tree/main/plugins/alpha")
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "clone")
	if _, err := fetchr.GitClone(fixture, dest); err != nil {
		t.Fatal(err)
	}
	if err := o.ResolveTree(dest, fetchr.GitRefExists, fetchr.GitDefaultBranch(dest)); err != nil {
		t.Fatalf("ResolveTree against a real clone: %v", err)
	}
	if o.Subpath != "plugins/alpha" {
		t.Fatalf("Subpath = %q, want plugins/alpha", o.Subpath)
	}

	src, err := source.Load(dest, o, o.ID(), "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(src.Plugins) != 1 || src.Plugins[0].Name != "alpha" {
		t.Fatalf("loaded %+v, want the alpha plugin only", src.Plugins)
	}

	// A ref the shallow clone does not carry must fail with a pointer to the
	// explicit form, never resolve against the default branch's tree.
	bad, err := source.ParseOrigin("https://github.com/o/r/tree/feature/x/plugins/alpha")
	if err != nil {
		t.Fatal(err)
	}
	err = bad.ResolveTree(dest, fetchr.GitRefExists, fetchr.GitDefaultBranch(dest))
	if err == nil {
		t.Fatal("resolved a ref absent from the clone")
	}
	for _, want := range []string{"default branch", "#"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

// A local path is never parsed as a forge URL, so a repository holding a real
// directory named "tree" keeps working.
func TestLocalPathWithTreeDirIsNotAForgeURL(t *testing.T) {
	fakeEnv(t)
	dir := t.TempDir()
	base := filepath.Join(dir, "tree", "main")
	if err := os.MkdirAll(filepath.Join(base, "skills", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "plugin.json"),
		[]byte(`{"name":"demo","version":"1.0.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "skills", "demo", "SKILL.md"),
		[]byte("---\nname: demo\ndescription: d\n---\n# demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "init", "-b", "main")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", "v1")

	// The plugin genuinely lives at tree/main inside the repo.
	if out, err := execute(t, "add", dir+"#tree/main"); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	if s := readSources(t); len(s) != 1 || s[0].Subpath != "tree/main" {
		t.Fatalf("sources = %+v, want subpath tree/main taken literally", s)
	}
}

// Digests must be taken over the same root everywhere. add/update record the
// effective root while doctor recomputed the whole fetched tree, so every
// subpath source reported `modified-cache` immediately after a clean add — and
// no command could clear it, because both sides disagreed by construction.
func TestDoctorCleanAfterSubpathAdd(t *testing.T) {
	fakeEnv(t)
	fixture := makeMultiPluginGitFixture(t)

	if out, err := execute(t, "add", fixture+"#plugins/alpha"); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	if out, err := execute(t, "install", "alpha/alpha", "-a", "claude-code", "--yes"); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}

	out, err := execute(t, "doctor")
	if err != nil {
		t.Fatalf("doctor reported issues after a clean add: %v\n%s", err, out)
	}
	if strings.Contains(out, "modified-cache") {
		t.Errorf("doctor flagged a freshly added subpath source:\n%s", out)
	}

	// A sibling plugin changing in the same repository is not this source's
	// content, so it must not disturb this source's digest either.
	if err := os.WriteFile(filepath.Join(fixture, "plugins", "beta", "skills", "beta", "SKILL.md"),
		[]byte("---\nname: beta\ndescription: d\n---\n# beta\nchanged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, fixture, "add", "-A")
	runGit(t, fixture, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", "beta only")

	if out, err := execute(t, "update", "--yes"); err != nil {
		t.Fatalf("update: %v\n%s", err, out)
	}
	if out, err := execute(t, "doctor"); err != nil || strings.Contains(out, "modified-cache") {
		t.Errorf("doctor flagged alpha after only beta changed: %v\n%s", err, out)
	}
}
