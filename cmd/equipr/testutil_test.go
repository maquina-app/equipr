package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/adrg/xdg"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/state"
)

// fakeEnv redirects $HOME and the equipr XDG dirs to fresh temp dirs and
// creates the four agent config dirs so they are "detected". It returns the
// fake $HOME.
//
// adrg/xdg caches ConfigHome/StateHome/CacheHome at package init, so a
// t.Setenv alone would not move them; we override the exported vars directly
// and restore them on cleanup (see AGENTS.md gotcha).
func fakeEnv(t *testing.T) string {
	t.Helper()
	return fakeEnvWithAgents(t, true)
}

// fakeEnvWithAgents is fakeEnv with a toggle for whether the agent config dirs
// are created (a false value yields a $HOME with no detectable agents).
func fakeEnvWithAgents(t *testing.T, agents bool) string {
	t.Helper()
	base := t.TempDir()
	t.Setenv("HOME", base)
	oldConfig, oldState, oldCache := xdg.ConfigHome, xdg.StateHome, xdg.CacheHome
	xdg.ConfigHome = filepath.Join(base, "config")
	xdg.StateHome = filepath.Join(base, "state")
	xdg.CacheHome = filepath.Join(base, "cache")
	t.Cleanup(func() {
		xdg.ConfigHome = oldConfig
		xdg.StateHome = oldState
		xdg.CacheHome = oldCache
	})
	if agents {
		for _, d := range []string{".claude", ".codex", ".config/opencode", ".pi/agent"} {
			if err := os.MkdirAll(filepath.Join(base, d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	} else {
		// Detection also looks for each agent's binary on $PATH, so a host that
		// actually has claude/codex/opencode/pi installed would otherwise make
		// this "no agents" $HOME detect three of them. Point $PATH at an empty
		// dir; no test in this branch shells out.
		t.Setenv("PATH", t.TempDir())
	}
	return base
}

// execute runs the real CLI (root command + cobra flag resolution) with the
// given args and returns captured output and the returned error. Exit-code
// mapping is asserted separately via exitCodeFor.
func execute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return runCLI(t, nil, args...)
}

// executeOut is like execute but captures only stdout (stderr is discarded), so
// progress messages don't corrupt `--json` parsing.
func executeOut(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return runCLI(t, io.Discard, args...)
}

func runCLI(t *testing.T, stderr io.Writer, args ...string) (string, error) {
	t.Helper()
	root := newRootCmd()
	var buf bytes.Buffer
	root.SetOut(&buf)
	if stderr == nil {
		root.SetErr(&buf)
	} else {
		root.SetErr(stderr)
	}
	root.SetArgs(args)
	err := root.Execute()
	return buf.String(), err
}

// writeSource registers a source directly (bypassing `add`/git) under the
// fake XDG state dir.
func writeSource(t *testing.T, id string, plugins []*model.Plugin, localDir string) {
	t.Helper()
	a := newApp()
	src := &model.Source{
		ID:       id,
		Type:     model.SourceTypePlugin,
		Origin:   localDir,
		Version:  "1.0.0",
		LocalDir: localDir,
		Plugins:  plugins,
		AddedAt:  time.Now(),
	}
	if err := a.sources.Save([]*model.Source{src}); err != nil {
		t.Fatal(err)
	}
}

// writeRecord writes a single install record under the fake XDG state dir.
func writeRecord(t *testing.T, rec *state.InstallRecord) {
	t.Helper()
	a := newApp()
	recs, err := a.installs.Load()
	if err != nil {
		t.Fatal(err)
	}
	recs = append(recs, rec)
	if err := a.installs.Save(recs); err != nil {
		t.Fatal(err)
	}
}

// readRecords returns the persisted install records.
func readRecords(t *testing.T) []*state.InstallRecord {
	t.Helper()
	a := newApp()
	recs, err := a.installs.Load()
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

// skillFixture returns a plugin source dir containing skills/demo/SKILL.md and
// a plugin metadata object describing it (matching how an AP source loads).
func skillFixture(t *testing.T) (string, *model.Plugin) {
	t.Helper()
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "skills", "demo")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# demo\nv1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	plugin := &model.Plugin{
		Name: "demo", Version: "1.0.0", SourceDir: ".",
		Skills: []model.Component{{Type: model.ComponentSkill, Name: "demo", Path: "skills/demo"}},
	}
	return dir, plugin
}

// makeGitFixture builds a git AP repo (root plugin.json + skills/demo/SKILL.md)
// and commits it, so `add` (which clones) and `update` (which pulls) work
// hermetically with no network.
func makeGitFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"),
		[]byte(`{"name":"demo","version":"1.0.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	skillDir := filepath.Join(dir, "skills", "demo")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# demo\nv1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "init", "-b", "main")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", "v1")
	return dir
}

// runGit runs git in dir with a clean global/system config so host user
// settings cannot affect the test.
func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = dir
	c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}
