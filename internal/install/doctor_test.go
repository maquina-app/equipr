package install

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/maquina-app/equipr/internal/source"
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
