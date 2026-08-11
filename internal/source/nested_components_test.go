package source

import (
	"path/filepath"
	"strings"
	"testing"
)

// Repos commonly group skills and commands in category directories. A
// one-level scan found none of them, so a marketplace like mattpocock/skills
// (35 skills under skills/<category>/<name>/) resolved its plugin with zero
// installable components.
func TestDiscoverNestedSkillsAndCommands(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "plugin.json", `{"name":"nested","version":"1.0.0"}`)
	writeFile(t, dir, "skills/engineering/tdd/SKILL.md", "# tdd")
	writeFile(t, dir, "skills/engineering/code-review/SKILL.md", "# code-review")
	writeFile(t, dir, "skills/misc/setup-pre-commit/SKILL.md", "# setup")
	writeFile(t, dir, "skills/flat/SKILL.md", "# flat")
	writeFile(t, dir, "commands/sdd/plan.md", "# plan")
	writeFile(t, dir, "commands/top.md", "# top")

	src, err := Load(dir, PlainOrigin(dir), "nested", "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	p := src.Plugins[0]

	// Named by leaf directory, located by full relative path.
	wantSkills := map[string]string{
		"code-review":      filepath.Join("skills", "engineering", "code-review"),
		"flat":             filepath.Join("skills", "flat"),
		"setup-pre-commit": filepath.Join("skills", "misc", "setup-pre-commit"),
		"tdd":              filepath.Join("skills", "engineering", "tdd"),
	}
	if len(p.Skills) != len(wantSkills) {
		t.Fatalf("got %d skills, want %d: %+v", len(p.Skills), len(wantSkills), p.Skills)
	}
	for _, c := range p.Skills {
		if want, ok := wantSkills[c.Name]; !ok {
			t.Errorf("unexpected skill %q", c.Name)
		} else if c.Path != want {
			t.Errorf("skill %q path = %q, want %q", c.Name, c.Path, want)
		}
	}

	wantCommands := map[string]string{
		"plan": filepath.Join("commands", "sdd", "plan.md"),
		"top":  filepath.Join("commands", "top.md"),
	}
	if len(p.Commands) != len(wantCommands) {
		t.Fatalf("got %d commands, want %d: %+v", len(p.Commands), len(wantCommands), p.Commands)
	}
	for _, c := range p.Commands {
		if want, ok := wantCommands[c.Name]; !ok {
			t.Errorf("unexpected command %q", c.Name)
		} else if c.Path != want {
			t.Errorf("command %q path = %q, want %q", c.Name, c.Path, want)
		}
	}
}

// A skill's own bundled files must not be mistaken for nested skills: the walk
// stops descending once a directory is identified as a skill.
func TestDiscoverStopsDescendingAtASkill(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "plugin.json", `{"name":"bundled","version":"1.0.0"}`)
	writeFile(t, dir, "skills/writer/SKILL.md", "# writer")
	writeFile(t, dir, "skills/writer/references/SKILL.md", "# an example, not a skill")

	src, err := Load(dir, PlainOrigin(dir), "bundled", "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := src.Plugins[0].Skills; len(got) != 1 || got[0].Name != "writer" {
		t.Errorf("skills = %+v, want just writer", got)
	}
}

// Leaf naming is not unique across a tree, and both components would install
// to the same path — so it is reported rather than one silently overwriting
// the other in the user's agent.
func TestDiscoverRejectsCollisions(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{
			name: "two skills in different categories",
			files: map[string]string{
				"skills/engineering/tdd/SKILL.md": "# a",
				"skills/misc/tdd/SKILL.md":        "# b",
			},
			want: []string{`"tdd"`, "engineering", "misc"},
		},
		{
			name: "a skill and a command",
			files: map[string]string{
				"skills/review/SKILL.md": "# skill",
				"commands/review.md":     "# command",
			},
			want: []string{`"review"`, "skills", "commands"},
		},
		{
			name: "two commands in different groups",
			files: map[string]string{
				"commands/a/plan.md": "# a",
				"commands/b/plan.md": "# b",
			},
			want: []string{`"plan"`},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, "plugin.json", `{"name":"clash","version":"1.0.0"}`)
			for path, body := range tc.files {
				writeFile(t, dir, path, body)
			}
			_, err := Load(dir, PlainOrigin(dir), "clash", "")
			if err == nil {
				t.Fatal("a name collision must be reported, not silently resolved")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not mention %s", err, want)
				}
			}
		})
	}
}

// A dot-directory inside skills/ is repo plumbing, not content.
func TestDiscoverSkipsDotDirs(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "plugin.json", `{"name":"dots","version":"1.0.0"}`)
	writeFile(t, dir, "skills/real/SKILL.md", "# real")
	writeFile(t, dir, "skills/.hidden/ghost/SKILL.md", "# ghost")

	src, err := Load(dir, PlainOrigin(dir), "dots", "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := src.Plugins[0].Skills; len(got) != 1 || got[0].Name != "real" {
		t.Errorf("skills = %+v, want just real", got)
	}
}
