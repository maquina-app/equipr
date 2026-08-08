package main

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maquina-app/equipr/internal/errcode"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/state"
)

// TestAllCommandsPresent covers the Phase 6 DoD: every command in the spec's
// command reference exists on the root command and is documented with a Short
// help string.
func TestAllCommandsPresent(t *testing.T) {
	root := newRootCmd()
	want := []string{"add", "list", "show", "install", "update", "remove", "uninstall", "doctor", "status"}
	have := map[string]bool{}
	for _, c := range root.Commands() {
		have[c.Name()] = true
	}
	for _, name := range want {
		if !have[name] {
			t.Errorf("command %q missing from equipr --help", name)
		}
		cmd, _, err := root.Find([]string{name})
		if err != nil {
			t.Fatalf("find %q: %v", name, err)
		}
		if cmd.Short == "" {
			t.Errorf("command %q has no help text", name)
		}
	}
}

// TestExitCodes verifies the sentinel→exit-code mapping (spec §14).
func TestExitCodes(t *testing.T) {
	if got := exitCodeFor(errNotFound("x")); got != ExitNotFound {
		t.Errorf("not-found -> %d, want %d", got, ExitNotFound)
	}
	if got := exitCodeFor(errcode.ErrNotFound); got != ExitNotFound {
		t.Errorf("errcode not-found -> %d, want %d", got, ExitNotFound)
	}
	if got := exitCodeFor(errcode.ErrConflict); got != ExitConflict {
		t.Errorf("errcode conflict -> %d, want %d", got, ExitConflict)
	}
	if got := exitCodeFor(exitErr(ExitDoctor, nil)); got != ExitDoctor {
		t.Errorf("exit doctor -> %d, want %d", got, ExitDoctor)
	}
	if got := exitCodeFor(errEnv("boom")); got != ExitEnv {
		t.Errorf("env -> %d, want %d", got, ExitEnv)
	}
	if got := exitCodeFor(errors.New("generic")); got != ExitError {
		t.Errorf("generic -> %d, want %d", got, ExitError)
	}
	if silentExit(exitErr(ExitDoctor, nil)) != true {
		t.Error("doctor exit should be silent (issues already printed)")
	}
}

func TestAddCommand(t *testing.T) {
	fakeEnv(t)
	fixture := makeGitFixture(t)

	out, err := execute(t, "add", fixture)
	if err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Added") {
		t.Errorf("add output missing confirmation: %s", out)
	}
	// sources.json should now contain the source.
	sources := readSources(t)
	if len(sources) != 1 || sources[0].ID == "" {
		t.Fatalf("sources after add = %+v, want 1", sources)
	}
}

func TestListCommand(t *testing.T) {
	fakeEnv(t)
	_, plugin := skillFixture(t)
	writeSource(t, "demo", []*model.Plugin{plugin}, "")

	out, err := execute(t, "list")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, "demo") {
		t.Errorf("list output missing source: %s", out)
	}

	// list --json must be valid and carry the source id.
	jout, err := execute(t, "list", "--json")
	if err != nil {
		t.Fatalf("list --json: %v", err)
	}
	var got struct {
		Sources []struct {
			ID          string `json:"id"`
			PluginCount int    `json:"plugin_count"`
		} `json:"sources"`
	}
	if err := json.Unmarshal([]byte(jout), &got); err != nil {
		t.Fatalf("list --json not valid JSON: %v\n%s", err, jout)
	}
	if len(got.Sources) != 1 || got.Sources[0].ID != "demo" || got.Sources[0].PluginCount != 1 {
		t.Errorf("list --json = %+v, want demo/1", got.Sources)
	}
}

func TestListSourceCommand(t *testing.T) {
	fakeEnv(t)
	_, plugin := skillFixture(t)
	writeSource(t, "demo", []*model.Plugin{plugin}, "")

	out, err := execute(t, "list", "demo")
	if err != nil {
		t.Fatalf("list demo: %v", err)
	}
	if !strings.Contains(out, "demo") || !strings.Contains(out, "1.0.0") {
		t.Errorf("list demo output missing plugin: %s", out)
	}

	// missing source → exit code 2.
	_, err = execute(t, "list", "nope")
	if exitCodeFor(err) != ExitNotFound {
		t.Errorf("list missing source exit = %d, want %d", exitCodeFor(err), ExitNotFound)
	}
}

func TestShowCommand(t *testing.T) {
	fakeEnv(t)
	_, plugin := skillFixture(t)
	writeSource(t, "demo", []*model.Plugin{plugin}, "")

	out, err := execute(t, "show", "demo")
	if err != nil {
		t.Fatalf("show demo: %v", err)
	}
	if !strings.Contains(out, "Source: demo") {
		t.Errorf("show source output: %s", out)
	}

	pout, err := execute(t, "show", "demo/demo")
	if err != nil {
		t.Fatalf("show demo/demo: %v", err)
	}
	if !strings.Contains(pout, "Plugin: demo") || !strings.Contains(pout, "1.0.0") {
		t.Errorf("show plugin output: %s", pout)
	}

	jout, err := execute(t, "show", "demo/demo", "--json")
	if err != nil {
		t.Fatalf("show --json: %v", err)
	}
	var got struct {
		Plugin struct {
			Name    string   `json:"name"`
			Skills  []string `json:"skills"`
			Version string   `json:"version"`
		} `json:"plugin"`
	}
	if err := json.Unmarshal([]byte(jout), &got); err != nil {
		t.Fatalf("show --json not valid: %v\n%s", err, jout)
	}
	if got.Plugin.Name != "demo" || len(got.Plugin.Skills) != 1 || got.Plugin.Skills[0] != "demo" {
		t.Errorf("show --json plugin = %+v", got.Plugin)
	}

	// missing plugin → exit code 2.
	_, err = execute(t, "show", "demo/nope")
	if exitCodeFor(err) != ExitNotFound {
		t.Errorf("show missing plugin exit = %d, want %d", exitCodeFor(err), ExitNotFound)
	}
}

func TestInstallCommand(t *testing.T) {
	home := fakeEnv(t)
	srcDir, plugin := skillFixture(t)
	writeSource(t, "demo", []*model.Plugin{plugin}, srcDir)

	// --yes + explicit agent installs without prompting into claude-code.
	out, err := execute(t, "install", "demo/demo", "--yes", "-a", "claude-code")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Installed") {
		t.Errorf("install output: %s", out)
	}
	recs := readRecords(t)
	if len(recs) != 1 || recs[0].Agent != "claude-code" {
		t.Fatalf("records = %+v, want 1 claude-code record", recs)
	}
	// target must exist at the claude-code skills dir.
	target := filepath.Join(home, ".claude", "skills", "demo")
	if _, err := os.Stat(target); err != nil {
		t.Errorf("installed target %s missing: %v", target, err)
	}
}

func TestInstallNoAgents(t *testing.T) {
	// No agent config dirs → nothing detected → environment error (exit 4).
	base := fakeEnvWithAgents(t, false)
	_ = base
	_, plugin := skillFixture(t)
	writeSource(t, "demo", []*model.Plugin{plugin}, "")

	_, err := execute(t, "install", "demo/demo", "--yes")
	if exitCodeFor(err) != ExitEnv {
		t.Errorf("install no-agents exit = %d, want %d (%v)", exitCodeFor(err), ExitEnv, err)
	}
}

func TestUpdateCommand(t *testing.T) {
	home := fakeEnv(t)
	fixture := makeGitFixture(t)
	_, plugin := skillFixture(t)
	plugin.Version = "1.0.0"
	writeSource(t, "demo", []*model.Plugin{plugin}, fixture)

	// install first so there is a record to update.
	if _, err := execute(t, "install", "demo/demo", "--yes", "-a", "claude-code"); err != nil {
		t.Fatalf("setup install: %v", err)
	}

	out, err := execute(t, "update")
	if err != nil {
		t.Fatalf("update: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Updated") {
		t.Errorf("update output: %s", out)
	}
	// claude-code copy target still exists after re-apply.
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "demo")); err != nil {
		t.Errorf("claude-code target missing after update: %v", err)
	}
}

func TestRemoveCommand(t *testing.T) {
	home := fakeEnv(t)
	target := filepath.Join(home, "target")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, plugin := skillFixture(t)
	writeSource(t, "demo", []*model.Plugin{plugin}, "")

	// a record exists (orphaned source after remove-without-purge).
	rec := &state.InstallRecord{
		SourceID: "demo", Plugin: "demo", Component: "demo",
		ComponentType: model.ComponentSkill, Agent: "claude-code",
		Mechanism: "copy", Target: target, SourcePath: target,
	}
	writeRecord(t, rec)

	out, err := execute(t, "remove", "demo")
	if err != nil {
		t.Fatalf("remove: %v\n%s", err, out)
	}
	if len(readSources(t)) != 0 {
		t.Errorf("sources not empty after remove")
	}
	if len(readRecords(t)) != 1 {
		t.Errorf("remove without --purge should leave the record orphaned")
	}

	// removing a missing source → exit code 2.
	_, err = execute(t, "remove", "missing")
	if exitCodeFor(err) != ExitNotFound {
		t.Errorf("remove missing exit = %d, want %d", exitCodeFor(err), ExitNotFound)
	}
}

func TestRemovePurge(t *testing.T) {
	home := fakeEnv(t)
	target := filepath.Join(home, ".claude", "skills", "demo")
	os.MkdirAll(target, 0o755)
	_, plugin := skillFixture(t)
	writeSource(t, "demo", []*model.Plugin{plugin}, target)

	rec := &state.InstallRecord{
		SourceID: "demo", Plugin: "demo", Component: "demo",
		ComponentType: model.ComponentSkill, Agent: "claude-code",
		Mechanism: "copy", Target: target, SourcePath: target,
	}
	writeRecord(t, rec)

	if _, err := execute(t, "remove", "demo", "--purge"); err != nil {
		t.Fatalf("remove --purge: %v", err)
	}
	if len(readSources(t)) != 0 || len(readRecords(t)) != 0 {
		t.Errorf("remove --purge should drop source and records")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Errorf("purge should remove installed target %s", target)
	}
}

func TestUninstallCommand(t *testing.T) {
	home := fakeEnv(t)
	target := filepath.Join(home, ".claude", "skills", "demo")
	os.MkdirAll(target, 0o755)
	rec := &state.InstallRecord{
		SourceID: "demo", Plugin: "demo", Component: "demo",
		ComponentType: model.ComponentSkill, Agent: "claude-code",
		Mechanism: "copy", Target: target, SourcePath: target,
	}
	writeRecord(t, rec)

	out, err := execute(t, "uninstall", "demo/demo")
	if err != nil {
		t.Fatalf("uninstall: %v\n%s", err, out)
	}
	if len(readRecords(t)) != 0 {
		t.Errorf("uninstall should drop the record")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Errorf("uninstall should remove installed target %s", target)
	}

	// uninstalling something not installed → exit code 2.
	_, err = execute(t, "uninstall", "demo/other")
	if exitCodeFor(err) != ExitNotFound {
		t.Errorf("uninstall missing exit = %d, want %d", exitCodeFor(err), ExitNotFound)
	}
}

func TestStatusCommand(t *testing.T) {
	home := fakeEnv(t)
	// one ok copy record + one missing record.
	// The copy target is an empty dir whose content hash is the SHA-256 of
	// empty input, which is what hashOf() returns for an empty dir.
	const emptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	target := filepath.Join(home, ".claude", "skills", "demo")
	os.MkdirAll(target, 0o755)
	_, plugin := skillFixture(t)
	writeSource(t, "demo", []*model.Plugin{plugin}, "")

	ok := &state.InstallRecord{
		SourceID: "demo", Plugin: "demo", Component: "demo",
		ComponentType: model.ComponentSkill, Agent: "claude-code",
		Mechanism: "copy", Target: target, SourcePath: target, Hash: emptySHA256,
	}
	missing := &state.InstallRecord{
		SourceID: "demo", Plugin: "demo", Component: "gone",
		ComponentType: model.ComponentSkill, Agent: "pi",
		Mechanism: "symlink", Target: filepath.Join(home, ".pi", "agent", "skills", "gone"),
	}
	writeRecord(t, ok)
	writeRecord(t, missing)

	out, err := execute(t, "status")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !strings.Contains(out, "ok") || !strings.Contains(out, "missing") {
		t.Errorf("status output: %s", out)
	}

	jout, err := execute(t, "status", "--json")
	if err != nil {
		t.Fatalf("status --json: %v", err)
	}
	var got struct {
		Entries []struct {
			Component string `json:"component"`
			State     string `json:"state"`
		} `json:"entries"`
	}
	if err := json.Unmarshal([]byte(jout), &got); err != nil {
		t.Fatalf("status --json not valid: %v\n%s", err, jout)
	}
	if len(got.Entries) != 2 {
		t.Errorf("status --json entries = %d, want 2", len(got.Entries))
	}
}

func TestDoctorCommand(t *testing.T) {
	home := fakeEnv(t)
	// orphaned record (source not registered).
	rec := &state.InstallRecord{
		SourceID: "ghost", Plugin: "p", Component: "c",
		ComponentType: model.ComponentSkill, Agent: "claude-code",
		Mechanism: "copy", Target: filepath.Join(home, "x"),
	}
	writeRecord(t, rec)

	out, err := execute(t, "doctor")
	if err == nil {
		t.Fatalf("doctor should return an error when issues are found")
	}
	if exitCodeFor(err) != ExitDoctor {
		t.Errorf("doctor exit = %d, want %d", exitCodeFor(err), ExitDoctor)
	}
	if !strings.Contains(out, "orphaned-record") {
		t.Errorf("doctor output missing orphaned-record: %s", out)
	}

	// doctor --json
	jout, err := execute(t, "doctor", "--json")
	if err == nil || exitCodeFor(err) != ExitDoctor {
		t.Errorf("doctor --json should still exit %d: %v", ExitDoctor, err)
	}
	var got struct {
		Issues []struct {
			Kind string `json:"kind"`
		} `json:"issues"`
	}
	if err := json.Unmarshal([]byte(jout), &got); err != nil {
		t.Fatalf("doctor --json not valid: %v\n%s", err, jout)
	}
	if len(got.Issues) == 0 || got.Issues[0].Kind != "orphaned-record" {
		t.Errorf("doctor --json issues = %+v", got.Issues)
	}

	// clean doctor exits 0.
	if _, err := execute(t, "remove", "ghost"); err != nil && exitCodeFor(err) != ExitNotFound {
		t.Fatalf("cleanup remove: %v", err)
	}
	// record still there → still orphaned; drop it by removing via purge path is
	// not possible (source absent). Instead clear records directly.
	a := newApp()
	if err := a.installs.Save(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := execute(t, "doctor"); err != nil {
		t.Errorf("clean doctor should exit 0, got %v (code %d)", err, exitCodeFor(err))
	}
}

func TestAddArchiveCommand(t *testing.T) {
	fakeEnv(t)

	// Build a zip wrapping a single "pkg-1.0.0/" root holding an AP plugin.
	zipPath := filepath.Join(t.TempDir(), "pkg-1.0.0.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	for rel, content := range map[string]string{
		"plugin.json":          `{"name":"demo","version":"1.0.0"}`,
		"skills/demo/SKILL.md": "# demo\nv1\n",
	} {
		w, err := zw.Create("pkg-1.0.0/" + rel)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	zw.Close()
	zf.Close()

	srv := httptest.NewServer(http.FileServer(http.Dir(filepath.Dir(zipPath))))
	defer srv.Close()

	out, err := execute(t, "add", srv.URL+"/pkg-1.0.0.zip")
	if err != nil {
		t.Fatalf("add archive: %v\n%s", err, out)
	}
	if !strings.Contains(out, "fetched via archive") {
		t.Errorf("add archive output: %s", out)
	}
	sources := readSources(t)
	if len(sources) != 1 || sources[0].Kind != model.OriginArchive || len(sources[0].Plugins) != 1 {
		t.Fatalf("sources after archive add = %+v", sources)
	}
}

// TestAddMarketplaceArchiveCommand verifies a multi-plugin marketplace packaged
// as an archive (zip) is detected, fetched, and parsed into all plugins.
func TestAddMarketplaceArchiveCommand(t *testing.T) {
	fakeEnv(t)

	zpath := filepath.Join(t.TempDir(), "market.zip")
	zf, err := os.Create(zpath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	files := map[string]string{
		".claude-plugin/marketplace.json": `{"name":"m","plugins":[
			{"name":"alpha","source":"./alpha","version":"1.0.0"},
			{"name":"beta","source":"./beta","version":"2.0.0"}]}`,
		"alpha/.claude-plugin/plugin.json":  `{"name":"alpha","version":"1.2.0"}`,
		"alpha/skills/alpha-skill/SKILL.md": "# alpha\n",
		"beta/.claude-plugin/plugin.json":   `{"name":"beta","version":"2.0.0"}`,
		"beta/skills/beta-skill/SKILL.md":   "# beta\n",
	}
	for rel, content := range files {
		// A single uniform wrapper dir "market/" so stripPrefix unwraps it.
		w, err := zw.Create("market/" + rel)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	zw.Close()
	zf.Close()

	srv := httptest.NewServer(http.FileServer(http.Dir(filepath.Dir(zpath))))
	defer srv.Close()

	out, err := execute(t, "add", srv.URL+"/market.zip")
	if err != nil {
		t.Fatalf("add marketplace archive: %v\n%s", err, out)
	}
	sources := readSources(t)
	if len(sources) != 1 || sources[0].Type != model.SourceTypeMarketplace {
		t.Fatalf("sources after marketplace archive add = %+v", sources)
	}
	if len(sources[0].Plugins) != 2 {
		t.Fatalf("parsed %d plugins, want 2", len(sources[0].Plugins))
	}
}

func TestAddNpmCommand(t *testing.T) {
	if _, err := exec.LookPath("npm"); err != nil {
		t.Skip("npm not installed; skipping")
	}
	fakeEnv(t)

	pkg := t.TempDir()
	for rel, content := range map[string]string{
		"package.json":         `{"name":"demo","version":"1.0.0"}`,
		"plugin.json":          `{"name":"demo","version":"1.0.0"}`,
		"skills/demo/SKILL.md": "# demo\nv1\n",
	} {
		p := filepath.Join(pkg, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(content), 0o644)
	}

	out, err := execute(t, "add", pkg)
	if err != nil {
		t.Fatalf("add npm(local): %v\n%s", err, out)
	}
	if !strings.Contains(out, "fetched via npm") {
		t.Errorf("add npm output: %s", out)
	}
	sources := readSources(t)
	if len(sources) != 1 || sources[0].Kind != model.OriginNPM || len(sources[0].Plugins) != 1 {
		t.Fatalf("sources after npm add = %+v", sources)
	}
}

// readSources returns the persisted source registry.
func readSources(t *testing.T) []*model.Source {
	t.Helper()
	a := newApp()
	sources, err := a.allSources()
	if err != nil {
		t.Fatal(err)
	}
	return sources
}
