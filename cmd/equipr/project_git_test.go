package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maquina-app/equipr/internal/gitexclude"
)

// gitProject creates a repository with one commit (plus any extra files,
// committed) and a linked worktree of it, returning the main checkout and the
// worktree, both canonical.
func gitProject(t *testing.T, files map[string]string) (main, wt string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main = filepath.Join(base, "repo")
	os.MkdirAll(main, 0o755)
	runGit(t, main, "init", "-q", "-b", "main")
	files["README"] = "x\n"
	for rel, body := range files {
		p := filepath.Join(main, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	runGit(t, main, "add", "-A")
	runGit(t, main, "-c", "user.email=t@e", "-c", "user.name=t", "commit", "-qm", "init")
	wt = filepath.Join(base, "feature-123")
	runGit(t, main, "worktree", "add", "-q", "-b", "feature-123", wt)
	return main, wt
}

func excludeFile(t *testing.T, main string) string {
	t.Helper()
	raw, _ := os.ReadFile(filepath.Join(main, ".git", "info", "exclude"))
	return string(raw)
}

func TestProjectInstallInLinkedWorktreeIsExcluded(t *testing.T) {
	_, _ = projectSetup(t)
	main, wt := gitProject(t, map[string]string{})
	// Lines the user wrote must survive every sync.
	userLines := "# my excludes\n*.local\n"
	os.WriteFile(filepath.Join(main, ".git", "info", "exclude"), []byte(userLines), 0o644)

	if out, err := executeOut(t, "install", "golden-plugin/golden", "--scope", "project", "--root", wt,
		"-a", "claude-code", "--yes"); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	if st := runGit(t, wt, "status", "--porcelain"); st != "" {
		t.Errorf("worktree not clean after install:\n%s", st)
	}
	ex := excludeFile(t, main)
	want := userLines + gitexclude.BeginMarker(wt) + "\n" +
		"/.claude/skills/demo/\n/.claude/skills/deploy/\n/.equipr/\n/.mcp.json\n" +
		gitexclude.EndMarker(wt) + "\n"
	if ex != want {
		t.Errorf("exclude file:\n%s\nwant:\n%s", ex, want)
	}
	// The main checkout is unaffected (its own status stays clean too).
	if st := runGit(t, main, "status", "--porcelain"); st != "" {
		t.Errorf("main checkout dirty:\n%s", st)
	}

	// Uninstalling one component drops only its line.
	if out, err := executeOut(t, "uninstall", "golden-plugin/golden:demo", "--scope", "project", "--root", wt); err != nil {
		t.Fatalf("uninstall: %v\n%s", err, out)
	}
	if ex := excludeFile(t, main); strings.Contains(ex, "/.claude/skills/demo/") || !strings.Contains(ex, "/.claude/skills/deploy/") {
		t.Errorf("after partial uninstall:\n%s", ex)
	}

	// Uninstalling everything leaves just .equipr/ (which still holds the lock
	// and the empty record list), the user's lines intact, and a clean tree.
	if out, err := executeOut(t, "uninstall", "golden-plugin/golden", "--scope", "project", "--root", wt); err != nil {
		t.Fatalf("uninstall: %v\n%s", err, out)
	}
	want = userLines + gitexclude.BeginMarker(wt) + "\n/.equipr/\n" + gitexclude.EndMarker(wt) + "\n"
	if ex := excludeFile(t, main); ex != want {
		t.Errorf("after full uninstall:\n%s\nwant:\n%s", ex, want)
	}
	if st := runGit(t, wt, "status", "--porcelain"); st != "" {
		t.Errorf("worktree not clean after uninstall:\n%s", st)
	}
}

func TestProjectNoGitExclude(t *testing.T) {
	_, _ = projectSetup(t)
	main, wt := gitProject(t, map[string]string{})
	if out, err := executeOut(t, "install", "golden-plugin/golden:demo", "--scope", "project", "--root", wt,
		"-a", "claude-code", "--yes", "--no-git-exclude"); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	if strings.Contains(excludeFile(t, main), "equipr") {
		t.Error("--no-git-exclude wrote an exclude block")
	}
	if st := runGit(t, wt, "status", "--porcelain"); !strings.Contains(st, ".claude/") {
		t.Errorf("expected untracked install to show in status:\n%s", st)
	}
}

func TestProjectGitExcludeFlagErrors(t *testing.T) {
	_, root := projectSetup(t) // a plain temp dir, not a repo
	_, err := executeOut(t, "install", "golden-plugin/golden:demo", "--scope", "project", "--root", root,
		"-a", "claude-code", "--yes", "--git-exclude")
	if err == nil || exitCodeFor(err) != ExitEnv {
		t.Errorf("--git-exclude outside a work tree: err=%v code=%d, want exit 4", err, exitCodeFor(err))
	}
	_, err = executeOut(t, "install", "golden-plugin/golden:demo", "-a", "claude-code", "--yes", "--git-exclude")
	if err == nil || exitCodeFor(err) != ExitError {
		t.Errorf("--git-exclude at user scope: err=%v, want usage error", err)
	}
	// Outside git, the default is simply off.
	if out, err := executeOut(t, "install", "golden-plugin/golden:demo", "--scope", "project", "--root", root,
		"-a", "claude-code", "--yes"); err != nil {
		t.Fatalf("install outside git: %v\n%s", err, out)
	}
}

const trackedMCP = "{\n  \"mcpServers\": {}\n}\n"

func TestProjectTrackedMCPRefused(t *testing.T) {
	_, _ = projectSetup(t)
	_, wt := gitProject(t, map[string]string{".mcp.json": trackedMCP})

	_, err := executeOut(t, "install", "golden-plugin/golden", "--scope", "project", "--root", wt,
		"-a", "claude-code", "--yes")
	if err == nil || exitCodeFor(err) != ExitConflict || !strings.Contains(err.Error(), "--allow-tracked") {
		t.Fatalf("want exit 3 naming --allow-tracked, got %v (code %d)", err, exitCodeFor(err))
	}
	// Refused before anything was written.
	if _, err := os.Stat(filepath.Join(wt, ".claude")); !os.IsNotExist(err) {
		t.Error("skills were installed despite the refusal")
	}
	if raw, _ := os.ReadFile(filepath.Join(wt, ".mcp.json")); string(raw) != trackedMCP {
		t.Errorf(".mcp.json changed: %s", raw)
	}

	// --on-conflict skip: the MCP server is skipped, the rest installs.
	if out, err := executeOut(t, "install", "golden-plugin/golden", "--scope", "project", "--root", wt,
		"-a", "claude-code", "--yes", "--on-conflict", "skip"); err != nil {
		t.Fatalf("install skip: %v\n%s", err, out)
	}
	if raw, _ := os.ReadFile(filepath.Join(wt, ".mcp.json")); string(raw) != trackedMCP {
		t.Errorf(".mcp.json changed under skip: %s", raw)
	}
	if st := runGit(t, wt, "status", "--porcelain"); st != "" {
		t.Errorf("worktree not clean:\n%s", st)
	}
}

func TestProjectTrackedMCPAllowed(t *testing.T) {
	_, _ = projectSetup(t)
	main, wt := gitProject(t, map[string]string{".mcp.json": trackedMCP})
	var stderr bytes.Buffer
	out, err := runCLI(t, &stderr, "install", "golden-plugin/golden", "--scope", "project", "--root", wt,
		"-a", "claude-code", "--yes", "--allow-tracked")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	if !strings.Contains(stderr.String(), ".mcp.json is tracked by git") {
		t.Errorf("no warning on stderr: %q", stderr.String())
	}
	raw, _ := os.ReadFile(filepath.Join(wt, ".mcp.json"))
	if !strings.Contains(string(raw), "golden-server") {
		t.Errorf("server not merged: %s", raw)
	}
	if strings.Contains(excludeFile(t, main), "/.mcp.json") {
		t.Error("a tracked .mcp.json was added to the exclude block")
	}
	if st := runGit(t, wt, "status", "--porcelain"); strings.TrimSpace(st) != "M .mcp.json" {
		t.Errorf("want only .mcp.json modified, got:\n%s", st)
	}
}
