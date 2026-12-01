package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maquina-app/equipr/internal/state"
)

// projectSetup adds the golden fixture as a source and returns the fake $HOME
// and a fresh, empty project root (canonicalized, as equipr will see it).
func projectSetup(t *testing.T) (home, root string) {
	t.Helper()
	home = fakeEnv(t)
	fixture := goldenFixture(t)
	if out, err := executeOut(t, "add", fixture); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return home, root
}

func projectRecords(t *testing.T, root string) []*state.InstallRecord {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, ".equipr", "installs.json"))
	if err != nil {
		t.Fatal(err)
	}
	var recs []*state.InstallRecord
	if err := json.Unmarshal(raw, &recs); err != nil {
		t.Fatal(err)
	}
	return recs
}

func TestProjectInstallIsolation(t *testing.T) {
	home, root := projectSetup(t)

	out, err := executeOut(t, "install", "golden-plugin/golden", "--scope", "project", "--root", root,
		"-a", "claude-code", "--yes")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	for _, p := range []string{".claude/skills/demo/SKILL.md", ".claude/skills/demo/notes.txt",
		".claude/skills/deploy/SKILL.md", ".mcp.json", ".equipr/installs.json"} {
		if _, err := os.Stat(filepath.Join(root, p)); err != nil {
			t.Errorf("expected %s in project root: %v", p, err)
		}
	}
	mcp, _ := os.ReadFile(filepath.Join(root, ".mcp.json"))
	if !strings.Contains(string(mcp), `"mcpServers"`) || !strings.Contains(string(mcp), "golden-server") {
		t.Errorf(".mcp.json missing server: %s", mcp)
	}

	// Nothing at user scope: no skills, no ~/.claude.json, no user records.
	if entries, _ := os.ReadDir(filepath.Join(home, ".claude")); len(entries) != 0 {
		t.Errorf("~/.claude was written to: %v", entries)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude.json")); !os.IsNotExist(err) {
		t.Errorf("~/.claude.json was written (err=%v)", err)
	}
	if _, err := os.Stat(filepath.Join(newApp().paths.StateDir, "installs.json")); !os.IsNotExist(err) {
		t.Errorf("user installs.json was written (err=%v)", err)
	}

	recs := projectRecords(t, root)
	if len(recs) != 3 {
		t.Fatalf("want 3 project records, got %d", len(recs))
	}
	for _, r := range recs {
		if filepath.IsAbs(r.Target) || strings.HasPrefix(r.Target, "..") {
			t.Errorf("project record target %q is not root-relative", r.Target)
		}
		if r.Mechanism == "symlink" {
			t.Errorf("project install used symlink for %s", r.Component)
		}
	}

	// Status reads the project records and reports relative targets.
	out, err = executeOut(t, "status", "--scope", "project", "--root", root)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !strings.Contains(out, ".claude/skills/demo") || strings.Contains(out, root) {
		t.Errorf("status should show root-relative targets:\n%s", out)
	}
	// User status sees none of it.
	out, _ = executeOut(t, "status")
	if !strings.Contains(out, "No installs recorded") {
		t.Errorf("user status should be empty:\n%s", out)
	}

	// Uninstall removes the files and records.
	if out, err := executeOut(t, "uninstall", "golden-plugin/golden", "--scope", "project", "--root", root); err != nil {
		t.Fatalf("uninstall: %v\n%s", err, out)
	}
	for _, p := range []string{".claude/skills/demo", ".claude/skills/deploy"} {
		if _, err := os.Stat(filepath.Join(root, p)); !os.IsNotExist(err) {
			t.Errorf("%s still present after uninstall", p)
		}
	}
	mcp, _ = os.ReadFile(filepath.Join(root, ".mcp.json"))
	if strings.Contains(string(mcp), "golden-server") {
		t.Errorf("MCP key not removed: %s", mcp)
	}
	if n := len(projectRecords(t, root)); n != 0 {
		t.Errorf("want 0 records after uninstall, got %d", n)
	}
}

// TestProjectRootDefaultsToCwd: --scope project with no --root installs into
// the working directory.
func TestProjectRootDefaultsToCwd(t *testing.T) {
	_, root := projectSetup(t)
	t.Chdir(root)
	if out, err := executeOut(t, "install", "golden-plugin/golden:demo", "--scope", "project",
		"-a", "claude-code", "--yes"); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(root, ".claude", "skills", "demo", "SKILL.md")); err != nil {
		t.Errorf("skill not installed into cwd: %v", err)
	}
}

func TestProjectScopeUsageErrors(t *testing.T) {
	_, root := projectSetup(t)
	cases := []struct {
		name string
		args []string
		code int
		msg  string
	}{
		{"root without project scope", []string{"install", "golden-plugin/golden", "--root", root, "-a", "claude-code", "--yes"},
			ExitError, "--root only applies"},
		{"root on status without scope", []string{"status", "--root", root}, ExitError, "--root only applies"},
		{"yes without agent", []string{"install", "golden-plugin/golden", "--scope", "project", "--root", root, "--yes"},
			ExitError, "needs at least one -a"},
		{"missing root", []string{"install", "golden-plugin/golden", "--scope", "project", "--root",
			filepath.Join(root, "nope"), "-a", "claude-code", "--yes"}, ExitNotFound, "does not exist"},
		{"bad scope", []string{"status", "--scope", "global"}, ExitError, "invalid --scope"},
		{"symlink at project scope", []string{"install", "golden-plugin/golden", "--scope", "project", "--root", root,
			"-a", "claude-code", "--yes", "--mechanism", "symlink"}, ExitError, "symlink is not available"},
		{"agent without project layout", []string{"install", "golden-plugin/golden", "--scope", "project", "--root", root,
			"-a", "codex", "--yes"}, ExitEnv, "codex has no verified project-scope location"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := executeOut(t, c.args...)
			if err == nil {
				t.Fatalf("want error")
			}
			if got := exitCodeFor(err); got != c.code {
				t.Errorf("exit %d, want %d (%v)", got, c.code, err)
			}
			if !strings.Contains(err.Error(), c.msg) {
				t.Errorf("error %q does not mention %q", err, c.msg)
			}
		})
	}
	// Nothing was written by any of the refused runs.
	if _, err := os.Stat(filepath.Join(root, ".claude")); !os.IsNotExist(err) {
		t.Errorf("a refused install wrote into the root")
	}
}

// TestProjectUnsupportedAgentSkipped: with --on-conflict skip, an agent with no
// project layout is skipped and the supported one still installs.
func TestProjectUnsupportedAgentSkipped(t *testing.T) {
	_, root := projectSetup(t)
	out, err := executeOut(t, "install", "golden-plugin/golden:demo", "--scope", "project", "--root", root,
		"-a", "claude-code", "-a", "codex", "--yes", "--on-conflict", "skip")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(root, ".claude", "skills", "demo")); err != nil {
		t.Errorf("claude-code skill missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".codex")); !os.IsNotExist(err) {
		t.Errorf("codex dir created for unsupported layout")
	}
	recs := projectRecords(t, root)
	if len(recs) != 1 || recs[0].Agent != "claude-code" {
		t.Errorf("want one claude-code record, got %+v", recs)
	}
}
