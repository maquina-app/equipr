package install

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/source"
	"github.com/maquina-app/equipr/internal/state"
)

// TestDoctorOrphanedRecord covers the Phase 5 DoD case: after `equipr remove`
// without --purge, doctor flags the orphaned install record.
func TestDoctorOrphanedRecord(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	// remove the source without purge -> records become orphaned
	if _, err := RemoveSource(RemoveParams{Home: home, State: st, Sources: sourcesStore, SourceID: "test"}); err != nil {
		t.Fatal(err)
	}

	issues, err := Doctor(DoctorParams{Home: home, State: st, Sources: sourcesStore})
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, is := range issues {
		if is.Kind == "orphaned-record" {
			found++
		}
	}
	if found != 4 {
		t.Fatalf("orphaned-record issues = %d, want 4", found)
	}
}

// TestDoctorVanishedConfigDir covers the DoD case: a target agent whose config
// dir disappeared is flagged.
func TestDoctorVanishedConfigDir(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	// the pi agent's config dir vanishes
	if err := os.RemoveAll(filepath.Join(home, ".pi", "agent")); err != nil {
		t.Fatal(err)
	}

	issues, err := Doctor(DoctorParams{Home: home, State: st, Sources: sourcesStore})
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, is := range issues {
		if is.Kind == "vanished-config-dir" && is.Record.Agent == "pi" {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("vanished-config-dir for pi = %d, want 1 (issues: %+v)", found, issues)
	}
}

// TestDoctorBrokenSymlink covers the DoD case: a symlink whose destination no
// longer exists is flagged.
func TestDoctorBrokenSymlink(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	// the pi skill is a symlink to the (cache) source; delete the source dir to
	// break it
	if err := os.RemoveAll(filepath.Join(cache, "skills", "demo")); err != nil {
		t.Fatal(err)
	}

	issues, err := Doctor(DoctorParams{Home: home, State: st, Sources: sourcesStore})
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, is := range issues {
		if is.Kind == "broken-symlink" && is.Record.Agent == "pi" {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("broken-symlink for pi = %d, want 1 (issues: %+v)", found, issues)
	}
}

// TestDoctorModifiedCache covers the equipr-extended doctor case: a source's
// cache dir no longer matches its recorded content digest.
func TestDoctorModifiedCache(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	// Record a content digest baseline for the source.
	srcs, err := sourcesStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	srcs[0].Digest = source.TreeDigest(cache)
	if err := sourcesStore.Save(srcs); err != nil {
		t.Fatal(err)
	}

	// Unchanged cache → no modified-cache issue.
	issues, err := Doctor(DoctorParams{Home: home, State: st, Sources: sourcesStore})
	if err != nil {
		t.Fatal(err)
	}
	for _, is := range issues {
		if is.Kind == "modified-cache" {
			t.Errorf("unexpected modified-cache on clean cache: %+v", is)
		}
	}

	// Tamper the cache → flagged.
	if err := os.WriteFile(filepath.Join(cache, "skills", "demo", "SKILL.md"), []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
	issues, err = Doctor(DoctorParams{Home: home, State: st, Sources: sourcesStore})
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, is := range issues {
		if is.Kind == "modified-cache" {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("modified-cache issues = %d, want 1 (%+v)", found, issues)
	}
}

func TestDoctorClean(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	issues, err := Doctor(DoctorParams{Home: home, State: st, Sources: sourcesStore})
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 {
		t.Fatalf("expected no issues, got: %+v", issues)
	}
}

// TestUpdatePersistsFreshDigest guards a regression where `update` re-applied
// new upstream content but never persisted the refreshed digest, because the
// save was gated on a plugin version change. An upstream edit without a version
// bump — the normal case for a skill — then left `doctor` comparing the new
// cache against a stale baseline and reporting modified-cache forever, with no
// command able to clear it.
func TestUpdatePersistsFreshDigest(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	srcs, err := sourcesStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	srcs[0].Digest = source.TreeDigest(cache)
	if err := sourcesStore.Save(srcs); err != nil {
		t.Fatal(err)
	}

	// Upstream content changes; the version deliberately does not.
	writeAP(t, repo, "1.0.0", "# demo\nv1-edited\n")
	commitAll(t, repo, "content only")

	if _, err := Update(UpdateParams{
		Home: home, State: st, Sources: sourcesStore, Policy: ConflictOverwrite,
	}); err != nil {
		t.Fatal(err)
	}

	// The new content must have propagated...
	got, err := os.ReadFile(filepath.Join(home, ".claude", "skills", "demo", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "# demo\nv1-edited\n" {
		t.Fatalf("update did not propagate content: %q", got)
	}

	// ...and doctor must be clean, because the digest was refreshed with it.
	issues, err := Doctor(DoctorParams{Home: home, State: st, Sources: sourcesStore})
	if err != nil {
		t.Fatal(err)
	}
	for _, is := range issues {
		if is.Kind == "modified-cache" {
			t.Errorf("stale digest after update: %s", is.Detail)
		}
	}
}

// Regression: doctor never validated MCP records against the agent config —
// only `status` did, and only status is diagnostic for "the key we wrote is
// gone". A user (or another tool) removing the server key left the record
// looking healthy to doctor forever. A missing key is now a missing-mcp
// finding; absent only when the config dir itself is gone (that is already
// its own vanished-config-dir finding).
func TestDoctorFlagsMissingMCPServer(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	_, sourcesStore, st, home := newUpdateHarness(t, repo)

	cfgPath := filepath.Join(home, ".claude.json")
	if err := os.WriteFile(cfgPath, []byte(`{"other":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := &state.InstallRecord{
		ID:            "test/demo/server@claude-code",
		SourceID:      "test",
		Plugin:        "demo",
		Component:     "server",
		ComponentType: model.ComponentMCP,
		Agent:         "claude-code",
		Mechanism:     string(agent.MechanismConfig),
		Target:        cfgPath,
	}
	if err := st.Save([]*state.InstallRecord{rec}); err != nil {
		t.Fatal(err)
	}

	issues, err := Doctor(DoctorParams{Home: home, State: st, Sources: sourcesStore})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, is := range issues {
		if is.Kind == "missing-mcp" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing-mcp not reported while the config lacks the key: %+v", issues)
	}

	// The key present means healthy again.
	merged, err := agent.ByID(agent.ClaudeCode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := merged.InstallMCP(agent.User(home), model.MCPEntry{Name: "server", Command: "echo"}); err != nil {
		t.Fatal(err)
	}
	issues, err = Doctor(DoctorParams{Home: home, State: st, Sources: sourcesStore})
	if err != nil {
		t.Fatal(err)
	}
	for _, is := range issues {
		if is.Kind == "missing-mcp" {
			t.Errorf("missing-mcp reported despite the key being present: %+v", is)
		}
	}

	// A vanished config dir means vanished-config-dir only, no double report.
	if err := os.Remove(cfgPath); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(home, ".claude")); err != nil {
		t.Fatal(err)
	}
	issues, err = Doctor(DoctorParams{Home: home, State: st, Sources: sourcesStore})
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, is := range issues {
		kinds[is.Kind]++
	}
	if kinds["missing-mcp"] != 0 {
		t.Errorf("missing-mcp stacked on vanished-config-dir: %+v", issues)
	}
	if kinds["vanished-config-dir"] != 1 {
		t.Errorf("vanished-config-dir missing: %+v", issues)
	}
}

// Regression: the missing-mcp check used a delimited text search, so a server
// whose key was gone still counted as present whenever its name appeared
// anywhere else in the file — and ~/.claude.json is full of such places: other
// projects' own mcpServers maps, URLs ("api.github.com" contains the token
// "github"), paths. Doctor stayed quiet on exactly the case it exists for.
func TestDoctorMissingMCPIgnoresNameElsewhereInConfig(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	_, sourcesStore, st, home := newUpdateHarness(t, repo)

	cfgPath := filepath.Join(home, ".claude.json")
	cfg := `{
  "mcpServers": {"other": {"command": "x", "args": ["https://api.github.com"]}},
  "projects": {"/work/app": {"mcpServers": {"github": {"command": "y"}}}}
}`
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := &state.InstallRecord{
		ID:            "test/demo/github@claude-code",
		SourceID:      "test",
		Plugin:        "demo",
		Component:     "github",
		ComponentType: model.ComponentMCP,
		Agent:         "claude-code",
		Mechanism:     string(agent.MechanismConfig),
		Target:        cfgPath,
	}
	if err := st.Save([]*state.InstallRecord{rec}); err != nil {
		t.Fatal(err)
	}

	issues, err := Doctor(DoctorParams{Home: home, State: st, Sources: sourcesStore})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, is := range issues {
		if is.Kind == "missing-mcp" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing-mcp not reported: the top-level key is gone, the name only survives elsewhere: %+v", issues)
	}

	entries, err := Status(st, sourcesStore)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].State != "missing" {
		t.Errorf("status = %+v, want the MCP record missing", entries)
	}
}
