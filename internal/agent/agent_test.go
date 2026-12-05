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

// emptyPath points $PATH at a directory with no executables, so detection sees
// only the config dirs the test created — the host's real `claude`/`codex`/…
// installs must not leak into the result.
func emptyPath(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
}

func TestDetect(t *testing.T) {
	emptyPath(t)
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
	got, err := a.InstallSkill(User(home), plugin, comp)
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
	got, err := a.InstallSkill(User(home), plugin, comp)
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
	got, err := a.InstallCommand(User(home), plugin, cmd)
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
	if _, err := a.InstallSkill(User(home), plugin, comp); err != nil {
		t.Fatal(err)
	}
	if _, err := a.InstallSkill(User(home), plugin, comp); err != nil {
		t.Fatalf("reinstall failed: %v", err)
	}
}

// An agent installed but never run has no config dir yet; it must still be
// offered, and the prompt must be able to say why it was.
func TestPresenceFromBinaryOnly(t *testing.T) {
	bin := t.TempDir()
	exe := filepath.Join(bin, "codex")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	home := makeHome(t)

	var got Presence
	for _, p := range Presences(home) {
		if p.Agent.ID == Codex {
			got = p
		}
	}
	if !got.Present() {
		t.Fatalf("codex on $PATH should be present: %+v", got)
	}
	if got.ConfigDir != "" {
		t.Errorf("ConfigDir = %q, want empty (no config dir was created)", got.ConfigDir)
	}
	if got.BinaryPath != exe {
		t.Errorf("BinaryPath = %q, want %q", got.BinaryPath, exe)
	}
	if got.Evidence() != "on PATH" {
		t.Errorf("Evidence() = %q, want \"on PATH\"", got.Evidence())
	}
	if ids := idsOf(Detect(home)); len(ids) != 1 || !ids[Codex] {
		t.Errorf("Detect = %v, want codex alone", ids)
	}
}

// The reverse signal: a config dir left behind by an agent that is not on
// $PATH still counts, so removing a binary does not orphan its installs.
func TestPresenceFromConfigOnly(t *testing.T) {
	emptyPath(t)
	home := makeHome(t, ".claude")

	for _, p := range Presences(home) {
		switch p.Agent.ID {
		case ClaudeCode:
			if !p.Present() || p.Evidence() != "configured" {
				t.Errorf("claude-code = %+v, want present and configured", p)
			}
		default:
			if p.Present() {
				t.Errorf("%s should be absent: %+v", p.Agent.ID, p)
			}
			if p.Evidence() != "not found" {
				t.Errorf("%s evidence = %q, want \"not found\"", p.Agent.ID, p.Evidence())
			}
		}
	}
}

// Both signals together are reported as such.
func TestPresenceEvidenceBothSignals(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	home := makeHome(t, ".claude")

	for _, p := range Presences(home) {
		if p.Agent.ID == ClaudeCode && p.Evidence() != "configured, on PATH" {
			t.Errorf("evidence = %q, want \"configured, on PATH\"", p.Evidence())
		}
	}
}

func idsOf(agents []*Agent) map[ID]bool {
	ids := map[ID]bool{}
	for _, a := range agents {
		ids[a.ID] = true
	}
	return ids
}

// Regression: All()/ByID used to hand out the package-level singletons, so
// `install --mechanism symlink` mutated claudeCode/codex/… permanently. In a
// one-shot CLI it's invisible; in anything composing commands (tests reusing
// the command tree) the override leaks into later runs. The registry must
// return fresh copies.
func TestAllReturnsCopies(t *testing.T) {
	first := All()
	first[0].Mechanism = "poisoned"
	first[0].DisplayName = "also poisoned"

	second := All()
	if second[0].Mechanism == "poisoned" || second[0].DisplayName == "also poisoned" {
		t.Fatalf("mutation leaked into the agent registry: %+v", second[0])
	}
	if second[0] == first[0] {
		t.Fatal("All() returned the same pointer twice; overrides would persist")
	}

	// Mutation of one agent's copy never reaches its siblings.
	third := All()
	for _, a := range third[1:] {
		if a.Mechanism == "poisoned" {
			t.Fatalf("sibling %s inherited a sibling's mutation", a.ID)
		}
	}
}
