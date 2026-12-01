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

func twoSkillFixture(t *testing.T) (string, *model.Plugin) {
	t.Helper()
	src := t.TempDir()
	for _, n := range []string{"a", "b"} {
		d := filepath.Join(src, "skills", n)
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "SKILL.md"), []byte("# "+n+"\n"), 0o644)
	}
	return src, &model.Plugin{Name: "p", Skills: []model.Component{
		{Type: model.ComponentSkill, Name: "a", Path: "skills/a"},
		{Type: model.ComponentSkill, Name: "b", Path: "skills/b"},
	}}
}

// Regression: installing one component of a plugin dropped the records of the
// plugin's other installed components, while their files stayed on disk —
// leaving installed skills equipr no longer knew about (status, update, and
// uninstall all skipped them).
func TestInstallOneComponentKeepsSiblingRecords(t *testing.T) {
	home := t.TempDir()
	st := state.NewStore(filepath.Join(home, "s", "lock"), filepath.Join(home, "s", "installs.json"))
	src, plugin := twoSkillFixture(t)
	cc, _ := agent.ByID(agent.ClaudeCode)
	run := func(comps []model.Component) *Result {
		t.Helper()
		res, err := Run(Params{Home: home, State: st, Agents: []*agent.Agent{cc}, Components: comps,
			SourceID: "s", Plugin: plugin, SourceDir: src, Policy: ConflictOverwrite})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	run(plugin.Skills)
	run(plugin.Skills[:1])

	recs, _ := st.Load()
	names := map[string]bool{}
	for _, r := range recs {
		names[r.Component] = true
	}
	if !names["a"] || !names["b"] || len(recs) != 2 {
		t.Fatalf("want records for a and b, got %v (%d)", names, len(recs))
	}
}

// Outcomes classify each placement: a fresh target is installed, a re-install
// of identical content is unchanged, and replacing a foreign target is
// overwritten.
func TestInstallOutcomes(t *testing.T) {
	home := t.TempDir()
	st := state.NewStore(filepath.Join(home, "s", "lock"), filepath.Join(home, "s", "installs.json"))
	src, plugin := twoSkillFixture(t)
	cc, _ := agent.ByID(agent.ClaudeCode)

	// A pre-existing, foreign "b" in the agent's skills dir.
	foreign := filepath.Join(home, ".claude", "skills", "b")
	os.MkdirAll(foreign, 0o755)
	os.WriteFile(filepath.Join(foreign, "SKILL.md"), []byte("theirs\n"), 0o644)

	run := func() map[string]OutcomeKind {
		t.Helper()
		res, err := Run(Params{Home: home, State: st, Agents: []*agent.Agent{cc}, Components: plugin.Skills,
			SourceID: "s", Plugin: plugin, SourceDir: src, Policy: ConflictOverwrite})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]OutcomeKind{}
		for _, o := range res.Outcomes {
			out[o.Component.Name] = o.Result
		}
		return out
	}
	first := run()
	if first["a"] != OutcomeInstalled || first["b"] != OutcomeOverwritten {
		t.Errorf("first run: %v", first)
	}
	second := run()
	if second["a"] != OutcomeUnchanged || second["b"] != OutcomeUnchanged {
		t.Errorf("second run: %v", second)
	}
	// Regression: overwriting a locally edited target was reported unchanged,
	// because only the source hash was compared.
	os.WriteFile(filepath.Join(home, ".claude", "skills", "a", "SKILL.md"), []byte("edited\n"), 0o644)
	if third := run(); third["a"] != OutcomeOverwritten || third["b"] != OutcomeUnchanged {
		t.Errorf("third run: %v", third)
	}
}

// Project scope stores targets relative to the root and never symlinks, even
// for an agent whose user-scope mechanism is symlink.
func TestProjectScopeRecordsAreRelative(t *testing.T) {
	root := t.TempDir()
	st := state.NewStore(filepath.Join(root, ".equipr", "lock"), filepath.Join(root, ".equipr", "installs.json"))
	src, plugin := twoSkillFixture(t)
	cc, _ := agent.ByID(agent.ClaudeCode)
	res, err := Run(Params{Scope: agent.Project(root), State: st, Agents: []*agent.Agent{cc},
		Components: plugin.Skills, SourceID: "s", Plugin: plugin, SourceDir: src, ResolvedSHA: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res.Records {
		if !filepath.IsAbs(r.Target) {
			t.Errorf("in-memory target should be absolute: %s", r.Target)
		}
	}
	recs, _ := st.Load()
	for _, r := range recs {
		if r.Target != ".claude/skills/"+r.Component {
			t.Errorf("stored target %q", r.Target)
		}
		if r.ResolvedSHA != "abc" {
			t.Errorf("resolved sha not stamped: %q", r.ResolvedSHA)
		}
		if !filepath.IsAbs(r.SourcePath) {
			t.Errorf("source path outside the root must stay absolute: %q", r.SourcePath)
		}
	}
	// And it loads back absolute, so status sees the real files.
	entries, err := StatusIn(agent.Project(root), st, config.NewSourcesStore(filepath.Join(root, "none.json")))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.State != "ok" {
			t.Errorf("%s: state %s", e.Component, e.State)
		}
	}
}
