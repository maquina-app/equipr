package gitexclude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const root = "/w/a"

var block = BeginMarker(root) + "\n/.claude/skills/a/\n/.equipr/\n" + EndMarker(root) + "\n"
var other = BeginMarker("/w/b") + "\n/.equipr/\n" + EndMarker("/w/b") + "\n"

func TestRender(t *testing.T) {
	lines := []string{"/.claude/skills/a/", "/.equipr/"}
	cases := []struct {
		name, before, after string
		lines               []string
	}{
		{"empty file gets block", "", block, lines},
		{"appended after user lines", "# git ls-files\n*.log\n", "# git ls-files\n*.log\n" + block, lines},
		{"missing trailing newline is fixed only at the seam", "*.log", "*.log\n" + block, lines},
		{"replaced in place", "a\n" + BeginMarker(root) + "\n/old/\n" + EndMarker(root) + "\nz\n",
			"a\n" + block + "z\n", lines},
		{"removed when empty", "a\n" + block + "z\n", "a\nz\n", nil},
		{"no block and nothing to write is a no-op", "a\n", "a\n", nil},
		{"CRLF user lines untouched", "a\r\nb\r\n", "a\r\nb\r\n" + block, lines},
		{"another root's block is left alone", "a\n" + other, "a\n" + other + block, lines},
		{"removing ours keeps theirs", other + block + "z\n", other + "z\n", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Render([]byte(c.before), root, c.lines)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.after {
				t.Errorf("got\n%q\nwant\n%q", got, c.after)
			}
		})
	}
}

func TestPrune(t *testing.T) {
	in := "x\n" + other + block + "y\n"
	got, err := Prune([]byte(in), func(r string) bool { return r == root })
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "x\n"+block+"y\n" {
		t.Errorf("got %q", got)
	}
}

func TestRenderUnterminatedBlockIsAnError(t *testing.T) {
	if _, err := Render([]byte("a\n"+BeginMarker(root)+"\n/x/\nb\n"), root, []string{"/y/"}); err == nil {
		t.Fatal("want error for a block with no end marker")
	}
}

func TestPattern(t *testing.T) {
	cases := map[string]string{
		".claude/skills/better-stimulus": "/.claude/skills/better-stimulus/",
		"weird*name[1]":                  `/weird\*name\[1\]/`,
	}
	for in, want := range cases {
		if got := Pattern(in, true); got != want {
			t.Errorf("Pattern(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Pattern(".mcp.json", false); got != "/.mcp.json" {
		t.Errorf("file pattern = %q", got)
	}
}

func gitCmd(t *testing.T, dir string, args ...string) string {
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

func populate(t *testing.T, wt string) {
	t.Helper()
	os.MkdirAll(filepath.Join(wt, ".claude", "skills", "a"), 0o755)
	os.WriteFile(filepath.Join(wt, ".claude", "skills", "a", "SKILL.md"), []byte("a\n"), 0o644)
	os.MkdirAll(filepath.Join(wt, ".equipr"), 0o755)
	os.WriteFile(filepath.Join(wt, ".equipr", "installs.json"), []byte("[]\n"), 0o644)
}

// Linked worktrees share the main repository's info/exclude. Each worktree
// syncs its own block; both end up clean; removing one worktree's patterns
// leaves the other's; and a deleted worktree's block is pruned on the next
// sync from anywhere.
func TestLinkedWorktrees(t *testing.T) {
	base, _ := filepath.EvalSymlinks(t.TempDir())
	main := filepath.Join(base, "main")
	os.MkdirAll(main, 0o755)
	gitCmd(t, main, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(main, "README"), []byte("x\n"), 0o644)
	gitCmd(t, main, "add", "-A")
	gitCmd(t, main, "-c", "user.email=t@e", "-c", "user.name=t", "commit", "-qm", "init")
	wtA, wtB := filepath.Join(base, "wt-a"), filepath.Join(base, "wt-b")
	gitCmd(t, main, "worktree", "add", "-q", wtA)
	gitCmd(t, main, "worktree", "add", "-q", "-b", "other", wtB)

	repoA, err := Resolve(wtA)
	if err != nil || repoA == nil {
		t.Fatalf("resolve: %v %v", repoA, err)
	}
	repoB, _ := Resolve(wtB)
	if repoA.ExcludeFile != filepath.Join(main, ".git", "info", "exclude") || repoB.ExcludeFile != repoA.ExcludeFile {
		t.Fatalf("worktrees should share the common exclude file: %s / %s", repoA.ExcludeFile, repoB.ExcludeFile)
	}

	pats := []string{Pattern(".claude/skills/a", true), Pattern(".equipr", true)}
	for _, wt := range []string{wtA, wtB} {
		populate(t, wt)
	}
	if _, err := repoA.Sync(pats); err != nil {
		t.Fatal(err)
	}
	if _, err := repoB.Sync(pats); err != nil {
		t.Fatal(err)
	}
	for _, wt := range []string{wtA, wtB} {
		if st := gitCmd(t, wt, "status", "--porcelain"); st != "" {
			t.Errorf("%s not clean:\n%s", wt, st)
		}
	}
	if !repoA.HasBlock() || !repoB.HasBlock() || !repoA.Ignored(".claude/skills/a/SKILL.md") {
		t.Error("blocks not detected / path not ignored")
	}

	// A shrinks to just .equipr/; B's block is untouched.
	if _, err := repoA.Sync([]string{Pattern(".equipr", true)}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(repoA.ExcludeFile)
	if !strings.Contains(string(raw), BeginMarker(wtB)+"\n/.claude/skills/a/\n/.equipr/\n"+EndMarker(wtB)) {
		t.Errorf("B's block changed:\n%s", raw)
	}

	// Deleting B's worktree leaves its block until the next sync prunes it.
	os.RemoveAll(wtB)
	if _, err := repoA.Sync([]string{Pattern(".equipr", true)}); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(repoA.ExcludeFile)
	if strings.Contains(string(raw), wtB) {
		t.Errorf("deleted worktree's block not pruned:\n%s", raw)
	}

	if r, err := Resolve(t.TempDir()); err != nil || r != nil {
		t.Errorf("non-repo resolve = %v, %v", r, err)
	}
}
