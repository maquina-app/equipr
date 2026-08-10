package install

import (
	"archive/zip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/config"
	"github.com/maquina-app/equipr/internal/fetchr"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/source"
	"github.com/maquina-app/equipr/internal/state"
)

// archiveSourceHarness builds an AP zip served over httptest, downloads it into
// a cache dir, and registers it as an archive source with a skill install
// record. Returns the cache path + stores + home.
func archiveSourceHarness(t *testing.T) (string, *config.SourcesStore, *state.Store, string) {
	t.Helper()
	// Build a zip wrapping a single "demo-1.0.0/" root holding an AP plugin.
	zpath := filepath.Join(t.TempDir(), "demo-1.0.0.zip")
	zf, err := os.Create(zpath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	for rel, content := range map[string]string{
		"plugin.json":          `{"name":"demo","version":"1.0.0"}`,
		"skills/demo/SKILL.md": "# demo\nv1\n",
	} {
		w, _ := zw.Create("demo-1.0.0/" + rel)
		w.Write([]byte(content))
	}
	zw.Close()
	zf.Close()

	srv := httptest.NewServer(http.FileServer(http.Dir(filepath.Dir(zpath))))
	t.Cleanup(srv.Close)
	url := srv.URL + "/demo-1.0.0.zip"

	cache := t.TempDir()
	if _, err := fetchr.ArchiveDownload(url, cache); err != nil {
		t.Fatal(err)
	}
	src, err := source.Load(cache, source.PlainOrigin(url), "demo", "")
	if err != nil {
		t.Fatal(err)
	}
	src.Kind = model.OriginArchive
	src.Digest = source.TreeDigest(cache)

	home := t.TempDir()
	for _, d := range []string{".claude", ".codex", ".config/opencode", ".pi/agent"} {
		os.MkdirAll(filepath.Join(home, d), 0o755)
	}
	stateDir := filepath.Join(home, ".local", "state", "equipr")
	st := state.NewStore(filepath.Join(stateDir, "equipr.lock"), filepath.Join(stateDir, "installs.json"))
	sourcesStore := config.NewSourcesStore(filepath.Join(stateDir, "sources.json"))
	if err := sourcesStore.Save([]*model.Source{src}); err != nil {
		t.Fatal(err)
	}

	// install the skill into claude-code so there is a record to update
	agents, _ := agent.DetectByIDs(home, []agent.ID{agent.ClaudeCode})
	if _, err := Run(Params{
		Home:       home,
		State:      st,
		Agents:     agents,
		Components: src.Plugins[0].Skills,
		SourceID:   "demo",
		Plugin:     src.Plugins[0],
		SourceDir:  cache,
	}); err != nil {
		t.Fatal(err)
	}
	return cache, sourcesStore, st, home
}

// TestUpdateArchiveSource verifies `update` re-fetches and re-applies a source
// whose origin is an archive URL (the §8 archive fetch path through update).
func TestUpdateArchiveSource(t *testing.T) {
	cache, sourcesStore, st, home := archiveSourceHarness(t)
	_ = cache
	_ = home

	res, err := Update(UpdateParams{
		Home:    home,
		State:   st,
		Sources: sourcesStore,
		Policy:  ConflictSkip,
	})
	if err != nil {
		t.Fatalf("update archive source: %v", err)
	}
	if len(res.Changes) != 1 || res.Changes[0].Kind != ChangeUpToDate {
		t.Fatalf("changes = %+v, want 1 up-to-date", res.Changes)
	}
	if res.Changes[0].NewVersion != "1.0.0" {
		t.Errorf("version = %q, want plugin.json version 1.0.0 (no git SHA)", res.Changes[0].NewVersion)
	}
}
