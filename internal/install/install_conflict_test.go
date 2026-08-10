package install

import (
	"path/filepath"
	"testing"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/source"
	"github.com/maquina-app/equipr/internal/state"
)

// TestInstallConflictPolicy verifies --on-conflict is honored by install.Run
// (Phase 5): a locally-modified target is not silently overwritten, and a skip
// preserves both the target and its record.
func TestInstallConflictPolicy(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, _, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	// user locally edits the claude copy
	mustWrite(t, filepath.Join(home, ".claude", "skills", "demo", "SKILL.md"), "# demo\nMY LOCAL EDIT\n")

	// Policy skip: local edit preserved, record kept, no prompt.
	res, err := Run(Params{
		Home:       home,
		State:      st,
		Agents:     mustAgents(t, home),
		Components: componentsOf(t, cache),
		SourceID:   "test",
		Plugin:     pluginOf(t, cache),
		SourceDir:  cache,
		Policy:     ConflictSkip,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := readInstalled(t, home); got != "# demo\nMY LOCAL EDIT\n" {
		t.Fatalf("skip did not preserve local edit: %q", got)
	}
	// claude's record must still be present
	if !hasRecord(t, st, "test", "demo", "claude-code") {
		t.Fatal("claude record dropped after conflict skip")
	}
	// Result.Records reports only what this run installed: the skipped
	// claude-code placement is absent, the other three agents are present.
	if len(res.Records) != 3 {
		t.Fatalf("run installed %d record(s), want 3 (claude-code skipped)", len(res.Records))
	}
	for _, r := range res.Records {
		if r.Agent == "claude-code" {
			t.Error("skipped claude-code placement reported as installed")
		}
	}
	// The manifest still holds all four: three fresh plus the preserved one.
	all, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 4 {
		t.Fatalf("manifest holds %d record(s), want 4", len(all))
	}

	// Policy overwrite: fresh content re-applied.
	if _, err := Run(Params{
		Home:       home,
		State:      st,
		Agents:     mustAgents(t, home),
		Components: componentsOf(t, cache),
		SourceID:   "test",
		Plugin:     pluginOf(t, cache),
		SourceDir:  cache,
		Policy:     ConflictOverwrite,
	}); err != nil {
		t.Fatal(err)
	}
	if got := readInstalled(t, home); got != "# demo\nv1\n" {
		t.Fatalf("overwrite did not restore source content: %q", got)
	}
}

// TestInstallConflictFail verifies --on-conflict=fail aborts the install.
func TestInstallConflictFail(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, _, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	mustWrite(t, filepath.Join(home, ".claude", "skills", "demo", "SKILL.md"), "# demo\nEDITED\n")

	_, err := Run(Params{
		Home:       home,
		State:      st,
		Agents:     mustAgents(t, home),
		Components: componentsOf(t, cache),
		SourceID:   "test",
		Plugin:     pluginOf(t, cache),
		SourceDir:  cache,
		Policy:     ConflictFail,
	})
	if err == nil {
		t.Fatal("expected error from --on-conflict=fail")
	}
}

// TestInstallFreshHasNoConflict verifies a clean first install (target absent)
// does not trigger the conflict path even with Policy fail.
func TestInstallFreshHasNoConflict(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, _, st, home := newUpdateHarness(t, repo)
	// first install with fail policy must succeed (no conflicts on fresh target)
	if _, err := Run(Params{
		Home:       home,
		State:      st,
		Agents:     mustAgents(t, home),
		Components: componentsOf(t, cache),
		SourceID:   "test",
		Plugin:     pluginOf(t, cache),
		SourceDir:  cache,
		Policy:     ConflictFail,
	}); err != nil {
		t.Fatal(err)
	}
}

func mustAgents(t *testing.T, home string) []*agent.Agent {
	t.Helper()
	agents, err := agent.DetectByIDs(home, agentIDsAll())
	if err != nil {
		t.Fatal(err)
	}
	return agents
}

func componentsOf(t *testing.T, cache string) []model.Component {
	t.Helper()
	src, err := source.Load(cache, source.PlainOrigin(cache), "test", "")
	if err != nil {
		t.Fatal(err)
	}
	return src.Plugins[0].Skills
}

func pluginOf(t *testing.T, cache string) *model.Plugin {
	t.Helper()
	src, err := source.Load(cache, source.PlainOrigin(cache), "test", "")
	if err != nil {
		t.Fatal(err)
	}
	return src.Plugins[0]
}

func hasRecord(t *testing.T, st *state.Store, sid, plugin, agentID string) bool {
	t.Helper()
	recs, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		if r.SourceID == sid && r.Plugin == plugin && r.Agent == agentID {
			return true
		}
	}
	return false
}
