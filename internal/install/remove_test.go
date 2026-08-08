package install

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/config"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/state"
)

// TestRemoveSourceWithoutPurgeLeavesOrphaned covers spec §13: `equipr remove`
// without --purge drops the registry entry but leaves install records (and
// installed files) in place, which doctor flags as orphaned.
func TestRemoveSourceWithoutPurgeLeavesOrphaned(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	res, err := RemoveSource(RemoveParams{Home: home, State: st, Sources: sourcesStore, SourceID: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if res.RemovedSource.ID != "test" {
		t.Fatalf("removed source id = %s", res.RemovedSource.ID)
	}
	if len(res.DroppedRecords) != 0 {
		t.Fatalf("non-purge remove must not drop records, got %d", len(res.DroppedRecords))
	}

	// registry entry gone
	srcs, _ := sourcesStore.Load()
	if len(srcs) != 0 {
		t.Fatalf("sources registry not empty: %+v", srcs)
	}
	// records still present
	recs, _ := st.Load()
	if len(recs) != 4 {
		t.Fatalf("records = %d, want 4 (orphaned)", len(recs))
	}
	// installed files still present
	if got := readInstalled(t, home); got != "# demo\nv1\n" {
		t.Fatalf("installed file removed: %q", got)
	}
	// cache clone still present
	if _, err := os.Stat(filepath.Join(cache, "skills", "demo", "SKILL.md")); err != nil {
		t.Fatalf("cache clone removed without purge: %v", err)
	}
}

// TestRemoveSourcePurge verifies --purge drops records, removes installed
// files (incl. MCP config keys) and deletes the cache clone.
func TestRemoveSourcePurge(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	res, err := RemoveSource(RemoveParams{Home: home, State: st, Sources: sourcesStore, SourceID: "test", Purge: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.DroppedRecords) != 4 {
		t.Fatalf("purge dropped %d records, want 4", len(res.DroppedRecords))
	}

	srcs, _ := sourcesStore.Load()
	if len(srcs) != 0 {
		t.Fatalf("registry not empty after purge")
	}
	recs, _ := st.Load()
	if len(recs) != 0 {
		t.Fatalf("records not empty after purge: %d", len(recs))
	}
	// installed copy removed
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "demo")); !os.IsNotExist(err) {
		t.Fatalf("installed skill still present after purge (err=%v)", err)
	}
	// symlink removed
	if _, err := os.Stat(filepath.Join(home, ".pi", "agent", "skills", "demo")); !os.IsNotExist(err) {
		t.Fatalf("pi symlink still present after purge (err=%v)", err)
	}
	// cache clone removed
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("cache clone still present after purge (err=%v)", err)
	}
}

// TestRemoveSourcePurgeMCP verifies purge removes an MCP server's config key.
func TestRemoveSourcePurgeMCP(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{".claude", ".codex", ".config/opencode", ".pi/agent"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	st := stateStoreAt(t, home)
	src := &model.Source{ID: "mcp", Type: model.SourceTypePlugin, Origin: "mcp", LocalDir: home}
	if err := sourcesStoreAt(t, home).Save([]*model.Source{src}); err != nil {
		t.Fatal(err)
	}
	agents, err := agentByIDs(t, home)
	if err != nil {
		t.Fatal(err)
	}
	plugin := &model.Plugin{Name: "srv", SourceID: "mcp", MCPServers: []model.MCPEntry{{Name: "s1", Command: "bun"}}}
	if _, err := Run(Params{
		Home: home, State: st, Agents: agents,
		Components: []model.Component{{Type: model.ComponentMCP, Name: "s1"}},
		SourceID:   "mcp", Plugin: plugin, SourceDir: t.TempDir(),
	}); err != nil {
		t.Fatal(err)
	}

	// codex config now has the table
	codexPath := filepath.Join(home, ".codex", "config.toml")
	raw, _ := os.ReadFile(codexPath)
	if string(raw) == "" {
		t.Fatal("codex config not written on install")
	}

	if _, err := RemoveSource(RemoveParams{Home: home, State: st, Sources: sourcesStoreAt(t, home), SourceID: "mcp", Purge: true}); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(codexPath)
	if string(raw) != "" {
		t.Fatalf("codex config not cleaned after purge: %q", raw)
	}
	recs, _ := st.Load()
	if len(recs) != 0 {
		t.Fatalf("records not empty after purge")
	}
}

// TestUninstallPlugin removes a plugin from every agent and drops records.
func TestUninstallPlugin(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	res, err := Uninstall(UninstallParams{Home: home, State: st, SourceID: "test", Plugin: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Removed) != 4 {
		t.Fatalf("removed %d records, want 4", len(res.Removed))
	}
	recs, _ := st.Load()
	if len(recs) != 0 {
		t.Fatalf("records not empty after uninstall")
	}
	// copy target removed
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "demo")); !os.IsNotExist(err) {
		t.Fatalf("claude skill still present (err=%v)", err)
	}
	// symlink removed
	if _, err := os.Stat(filepath.Join(home, ".pi", "agent", "skills", "demo")); !os.IsNotExist(err) {
		t.Fatalf("pi symlink still present (err=%v)", err)
	}
	// sources registry untouched
	srcs, _ := sourcesStore.Load()
	if len(srcs) != 1 {
		t.Fatalf("uninstall must not touch sources registry")
	}
}

// TestUninstallNotInstalled verifies uninstalling something never installed
// errors and changes nothing.
func TestUninstallNotInstalled(t *testing.T) {
	home := t.TempDir()
	st := stateStoreAt(t, home)
	_, err := Uninstall(UninstallParams{Home: home, State: st, SourceID: "test", Plugin: "nope"})
	if err == nil {
		t.Fatal("expected error uninstalling something not installed")
	}
}

func stateStoreAt(t *testing.T, home string) *state.Store {
	t.Helper()
	return state.NewStore(filepath.Join(home, ".local", "state", "equipr", "equipr.lock"),
		filepath.Join(home, ".local", "state", "equipr", "installs.json"))
}

func sourcesStoreAt(t *testing.T, home string) *config.SourcesStore {
	t.Helper()
	return config.NewSourcesStore(filepath.Join(home, ".local", "state", "equipr", "sources.json"))
}

func agentByIDs(t *testing.T, home string) ([]*agent.Agent, error) {
	t.Helper()
	return agent.DetectByIDs(home, agentIDsAll())
}
