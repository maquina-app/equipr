package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maquina-app/equipr/internal/model"
)

// pinFixture is the golden fixture with tag v1 and branch "release" on its
// first commit, and main one commit ahead (skill content "v2").
func pinFixture(t *testing.T) (repo, v1 string) {
	t.Helper()
	repo = goldenFixture(t)
	v1 = strings.TrimSpace(runGit(t, repo, "rev-parse", "HEAD"))
	runGit(t, repo, "tag", "v1")
	runGit(t, repo, "branch", "release")
	commitSkill(t, repo, "v2")
	return repo, v1
}

// commitSkill rewrites skills/demo/SKILL.md on the checked-out branch.
func commitSkill(t *testing.T, repo, body string) string {
	t.Helper()
	os.WriteFile(filepath.Join(repo, "skills", "demo", "SKILL.md"), []byte("# demo\n"+body+"\n"), 0o644)
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", body)
	return strings.TrimSpace(runGit(t, repo, "rev-parse", "HEAD"))
}

func loadSource(t *testing.T, id string) *model.Source {
	t.Helper()
	list, err := newApp().sources.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("source %s not registered", id)
	return nil
}

func skillBody(t *testing.T, dir string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestAddRefPinsTag(t *testing.T) {
	home := fakeEnv(t)
	repo, v1 := pinFixture(t)

	out, err := executeOut(t, "add", repo, "--ref", "v1")
	if err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	src := loadSource(t, "golden-plugin")
	if src.Ref != "v1" || src.ResolvedSHA != v1 {
		t.Fatalf("ref=%q sha=%q, want v1 %s", src.Ref, src.ResolvedSHA, v1)
	}
	wantDir := filepath.Join(newApp().paths.CacheDir, "sources", "golden-plugin@"+v1[:12])
	if src.LocalDir != wantDir {
		t.Errorf("LocalDir %s, want %s", src.LocalDir, wantDir)
	}

	// list/show expose the pin.
	out, _ = executeOut(t, "list", "--json")
	if !strings.Contains(out, `"ref": "v1"`) || !strings.Contains(out, `"resolved_sha": "`+v1+`"`) {
		t.Errorf("list --json missing pin:\n%s", out)
	}
	if out, _ = executeOut(t, "list"); !strings.Contains(out, "golden-plugin@v1") {
		t.Errorf("list missing @v1:\n%s", out)
	}
	if out, _ = executeOut(t, "show", "golden-plugin/golden", "--json"); !strings.Contains(out, `"resolved_sha": "`+v1+`"`) {
		t.Errorf("show plugin --json missing pin:\n%s", out)
	}

	// Install, then move main on: the tag keeps its content through update.
	if out, err := executeOut(t, "install", "golden-plugin/golden:demo", "-a", "claude-code", "--yes"); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	target := filepath.Join(home, ".claude", "skills", "demo")
	if got := skillBody(t, target); got != "# demo\nv1\n" {
		t.Fatalf("installed %q", got)
	}
	if recs := readRecords(t); recs[0].ResolvedSHA != v1 {
		t.Errorf("record resolved_sha %q", recs[0].ResolvedSHA)
	}
	commitSkill(t, repo, "v3")
	out, err = executeOut(t, "update", "--yes")
	if err != nil {
		t.Fatalf("update: %v\n%s", err, out)
	}
	if strings.Contains(out, "moved") {
		t.Errorf("a tag pin reported a move:\n%s", out)
	}
	if got := skillBody(t, target); got != "# demo\nv1\n" {
		t.Errorf("tag pin content changed on update: %q", got)
	}
}

func TestBranchPinMoveIsReported(t *testing.T) {
	home := fakeEnv(t)
	repo, v1 := pinFixture(t)
	if out, err := executeOut(t, "add", repo, "--ref", "release"); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	if out, err := executeOut(t, "install", "golden-plugin/golden:demo", "-a", "claude-code", "--yes"); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	oldDir := loadSource(t, "golden-plugin").LocalDir

	runGit(t, repo, "checkout", "-q", "release")
	moved := commitSkill(t, repo, "release-2")
	runGit(t, repo, "checkout", "-q", "main")

	out, err := executeOut(t, "update", "--yes", "--json")
	if err != nil {
		t.Fatalf("update: %v\n%s", err, out)
	}
	var rep struct {
		Moved []struct{ SourceID, Ref, From, To string } `json:"moved"`
	}
	json.Unmarshal([]byte(out), &rep)
	if len(rep.Moved) != 1 || rep.Moved[0].From != v1 || rep.Moved[0].To != moved || rep.Moved[0].Ref != "release" {
		t.Fatalf("moved = %+v\n%s", rep.Moved, out)
	}
	if got := skillBody(t, filepath.Join(home, ".claude", "skills", "demo")); got != "# demo\nrelease-2\n" {
		t.Errorf("branch pin not re-applied: %q", got)
	}
	src := loadSource(t, "golden-plugin")
	if src.ResolvedSHA != moved || src.LocalDir == oldDir {
		t.Errorf("registry not moved: %s %s", src.ResolvedSHA, src.LocalDir)
	}
	rec := readRecords(t)[0]
	if rec.ResolvedSHA != moved || !strings.HasPrefix(rec.SourcePath, src.LocalDir+string(filepath.Separator)) {
		t.Errorf("record not rebased: sha=%s path=%s", rec.ResolvedSHA, rec.SourcePath)
	}
	// The old commit's tree is kept: a project install elsewhere may still use it.
	if _, err := os.Stat(oldDir); err != nil {
		t.Errorf("old pinned entry removed: %v", err)
	}
}

func TestShaPinAndRestore(t *testing.T) {
	fakeEnv(t)
	repo, v1 := pinFixture(t)
	if out, err := executeOut(t, "add", repo, "--ref", v1); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	src := loadSource(t, "golden-plugin")
	if src.ResolvedSHA != v1 {
		t.Fatalf("sha pin resolved to %s", src.ResolvedSHA)
	}
	// A missing cache entry is re-fetched at the recorded commit on install.
	os.RemoveAll(src.LocalDir)
	proj, _ := filepath.EvalSymlinks(t.TempDir())
	var stderr bytes.Buffer
	if out, err := runCLI(t, &stderr, "install", "golden-plugin/golden:demo", "--scope", "project", "--root", proj,
		"-a", "claude-code", "--yes"); err != nil {
		t.Fatalf("install: %v\n%s\n%s", err, out, stderr.String())
	}
	if !strings.Contains(stderr.String(), "cache entry missing") {
		t.Errorf("no restore message: %s", stderr.String())
	}
	if got := skillBody(t, filepath.Join(proj, ".claude", "skills", "demo")); got != "# demo\nv1\n" {
		t.Errorf("restored content %q", got)
	}
	if recs := projectRecords(t, proj); recs[0].ResolvedSHA != v1 {
		t.Errorf("project record sha %q", recs[0].ResolvedSHA)
	}
}

// Pinning must not change what an existing unpinned install points at: the
// pinned tree is fetched into its own entry, and the unpinned tree a symlinked
// install resolves through is left alone.
func TestPinLeavesUnpinnedTreeAlone(t *testing.T) {
	home := fakeEnv(t)
	repo, _ := pinFixture(t)
	if out, err := executeOut(t, "add", repo); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	if out, err := executeOut(t, "install", "golden-plugin/golden:demo", "-a", "opencode", "--yes"); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	link := filepath.Join(home, ".config", "opencode", "skills", "demo")
	before := skillBody(t, link)

	var stderr bytes.Buffer
	if out, err := runCLI(t, &stderr, "add", repo, "--ref", "v1"); err != nil {
		t.Fatalf("add --ref: %v\n%s", err, out)
	}
	if !strings.Contains(stderr.String(), "Pinned golden-plugin to v1") {
		t.Errorf("no pin message: %s", stderr.String())
	}
	if got := skillBody(t, link); got != before {
		t.Errorf("unpinned install changed: %q -> %q", before, got)
	}

	// Re-adding without --ref unpins.
	stderr.Reset()
	if out, err := runCLI(t, &stderr, "add", repo); err != nil {
		t.Fatalf("re-add: %v\n%s", err, out)
	}
	if !strings.Contains(stderr.String(), "Unpinned golden-plugin") {
		t.Errorf("no unpin message: %s", stderr.String())
	}
	src := loadSource(t, "golden-plugin")
	if src.Ref != "" || src.ResolvedSHA != "" || filepath.Base(src.LocalDir) != "golden-plugin" {
		t.Errorf("not unpinned: %+v", src)
	}

	// remove --purge deletes the unpinned tree and every pinned one.
	if out, err := executeOut(t, "remove", "golden-plugin", "--purge"); err != nil {
		t.Fatalf("remove: %v\n%s", err, out)
	}
	entries, _ := os.ReadDir(filepath.Join(newApp().paths.CacheDir, "sources"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "golden-plugin") {
			t.Errorf("cache entry %s survived --purge", e.Name())
		}
	}
}

func TestAddRefRejected(t *testing.T) {
	fakeEnv(t)
	cases := map[string][]string{
		"archive": {"add", "https://example.invalid/pkg.zip", "--ref", "v1"},
		"npm":     {"add", "npm:left-pad", "--ref", "v1"},
		"tree":    {"add", "https://github.com/o/r/tree/main/plugins/x", "--ref", "v1"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := executeOut(t, args...)
			if err == nil || exitCodeFor(err) != ExitError || !strings.Contains(err.Error(), "--ref") {
				t.Errorf("want usage error naming --ref, got %v", err)
			}
		})
	}
}
