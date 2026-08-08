package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/maquina-app/equipr/internal/model"
)

// makePlugin builds a plugin source dir with a skill and a command.
func makePlugin(t *testing.T) (string, model.Component, model.Component) {
	t.Helper()
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "skills", "demo")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmdDir := filepath.Join(dir, "commands")
	if err := os.MkdirAll(cmdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cmdDir, "run.md"), []byte("# run\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir,
		model.Component{Type: model.ComponentSkill, Name: "demo", Path: "skills/demo"},
		model.Component{Type: model.ComponentCommand, Name: "run", Path: "commands/run.md"}
}

// makeHome creates a $HOME with the given agent config dirs present.
func makeHome(t *testing.T, dirs ...string) string {
	t.Helper()
	home := t.TempDir()
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func byID(t *testing.T, id ID) *Agent {
	t.Helper()
	a, err := ByID(id)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestDetect(t *testing.T) {
	home := makeHome(t, ".claude", ".pi/agent")
	got := Detect(home)
	ids := map[ID]bool{}
	for _, a := range got {
		ids[a.ID] = true
	}
	if !ids[ClaudeCode] || !ids[Pi] {
		t.Fatalf("expected claude-code + pi detected, got %v", got)
	}
	if ids[Codex] || ids[OpenCode] {
		t.Fatalf("codex/opencode should be absent, got %v", got)
	}
}

func TestInstallSkillCopy(t *testing.T) {
	plugin, comp, _ := makePlugin(t)
	home := makeHome(t, ".claude")
	a := byID(t, ClaudeCode)
	got, err := a.InstallSkill(home, plugin, comp)
	if err != nil {
		t.Fatal(err)
	}
	if got.Mechanism != MechanismCopy {
		t.Fatalf("mechanism = %s, want copy", got.Mechanism)
	}
	// copied dir must be a real dir (not a symlink) with SKILL.md
	fi, err := os.Lstat(got.Target)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("target not a real dir: %v %v", fi, err)
	}
	if _, err := os.Stat(filepath.Join(got.Target, "SKILL.md")); err != nil {
		t.Fatalf("SKILL.md missing: %v", err)
	}
}

func TestInstallSkillSymlink(t *testing.T) {
	plugin, comp, _ := makePlugin(t)
	home := makeHome(t, ".pi/agent")
	a := byID(t, Pi)
	got, err := a.InstallSkill(home, plugin, comp)
	if err != nil {
		t.Fatal(err)
	}
	if got.Mechanism != MechanismSymlink {
		t.Fatalf("mechanism = %s, want symlink", got.Mechanism)
	}
	fi, err := os.Lstat(got.Target)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("target should be a symlink")
	}
	wantSrc := filepath.Join(plugin, comp.Path)
	if res, err := filepath.EvalSymlinks(got.Target); err != nil || filepath.Clean(res) != filepath.Clean(mustEval(t, wantSrc)) {
		t.Fatalf("symlink resolves to %s, want %s", res, wantSrc)
	}
}

func mustEval(t *testing.T, p string) string {
	t.Helper()
	res, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestInstallCommandNormalizesToSKILL(t *testing.T) {
	plugin, _, cmd := makePlugin(t)
	home := makeHome(t, ".config/opencode")
	a := byID(t, OpenCode)
	got, err := a.InstallCommand(home, plugin, cmd)
	if err != nil {
		t.Fatal(err)
	}
	// commands must land as <name>/SKILL.md everywhere
	want := filepath.Join(home, ".config", "opencode", "skills", "run", "SKILL.md")
	if got.Target != want {
		t.Fatalf("target = %s, want %s", got.Target, want)
	}
}

func TestInstallIdempotent(t *testing.T) {
	plugin, comp, _ := makePlugin(t)
	home := makeHome(t, ".codex")
	a := byID(t, Codex)
	if _, err := a.InstallSkill(home, plugin, comp); err != nil {
		t.Fatal(err)
	}
	if _, err := a.InstallSkill(home, plugin, comp); err != nil {
		t.Fatalf("reinstall failed: %v", err)
	}
}
