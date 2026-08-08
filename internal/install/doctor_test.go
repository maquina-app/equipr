package install

import (
	"os"
	"path/filepath"
	"testing"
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

// TestDoctorClean verifies a healthy setup reports no issues.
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
