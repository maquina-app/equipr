package main

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// updateGolden rewrites testdata/golden/* from the current output. Run it only
// when an output change is intended, and review the diff: these files are the
// guard that user-scope behavior stays exactly what 0.4.0 shipped.
var updateGolden = flag.Bool("update-golden", false, "rewrite golden files")

// goldenFixture builds a git AP repo with one skill, one command, and one MCP
// server, committed at a fixed date so its SHA — and every output derived from
// it — is stable across runs.
func goldenFixture(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_AUTHOR_DATE", "2026-01-01T00:00:00Z")
	t.Setenv("GIT_COMMITTER_DATE", "2026-01-01T00:00:00Z")
	dir := filepath.Join(t.TempDir(), "golden-plugin")
	files := map[string]string{
		"plugin.json":           `{"name":"golden","version":"1.0.0","description":"Golden fixture"}`,
		"skills/demo/SKILL.md":  "# demo\nv1\n",
		"skills/demo/notes.txt": "helper\n",
		"commands/deploy.md":    "# deploy\n",
		"mcp.json":              `{"mcpServers":{"golden-server":{"command":"npx","args":["-y","@golden/server"]}}}`,
	}
	for rel, body := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, dir, "init", "-q", "-b", "main")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", "v1")
	return dir
}

var timestampRE = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})`)

// normalize replaces the per-run temp paths and wall-clock times so output can
// be compared byte-for-byte across runs and machines.
func normalize(s string, repl map[string]string) string {
	// Longest first, so a path is never half-replaced by a shorter prefix.
	keys := make([]string, 0, len(repl))
	for k := range repl {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	for _, k := range keys {
		s = strings.ReplaceAll(s, k, repl[k])
	}
	return timestampRE.ReplaceAllString(s, "<TIME>")
}

func pathReplacements(paths map[string]string) map[string]string {
	out := map[string]string{}
	for p, label := range paths {
		out[p] = label
		if r, err := filepath.EvalSymlinks(p); err == nil {
			out[r] = label
		}
	}
	return out
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name)
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v (run go test -run TestGolden -update-golden)", path, err)
	}
	if string(want) != got {
		t.Errorf("%s differs from golden\n--- want\n%s\n--- got\n%s", name, want, got)
	}
}

// treeListing lists every file under dir with its content, relative paths
// sorted, so a golden captures exactly what landed on disk.
func treeListing(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	var rels []string
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		rels = append(rels, rel)
		return nil
	})
	sort.Strings(rels)
	for _, rel := range rels {
		p := filepath.Join(dir, rel)
		fi, _ := os.Lstat(p)
		if fi.Mode()&os.ModeSymlink != 0 {
			dest, _ := os.Readlink(p)
			b.WriteString("== " + filepath.ToSlash(rel) + " -> " + dest + "\n")
			continue
		}
		raw, _ := os.ReadFile(p)
		b.WriteString("== " + filepath.ToSlash(rel) + "\n" + string(raw))
		if len(raw) > 0 && raw[len(raw)-1] != '\n' {
			b.WriteString("\n")
		}
	}
	return b.String()
}

// TestGoldenUserScope walks every command at user scope with no 0.5.0 flags
// and compares stdout, the state files, and the files placed under $HOME with
// the goldens recorded from 0.4.0. It is the guard for "existing commands with
// no new flags behave exactly as before".
func TestGoldenUserScope(t *testing.T) {
	home := fakeEnv(t)
	fixture := goldenFixture(t)
	repl := pathReplacements(map[string]string{home: "$HOME", fixture: "$FIXTURE"})

	steps := []struct {
		name string
		args []string
	}{
		{"add.txt", []string{"add", fixture}},
		{"add.json", []string{"add", fixture, "--json"}},
		{"list.txt", []string{"list"}},
		{"list-components.txt", []string{"list", "-c"}},
		{"list.json", []string{"list", "--json"}},
		{"show.txt", []string{"show", "golden-plugin/golden"}},
		{"show.json", []string{"show", "golden-plugin/golden", "--json"}},
		{"install.txt", []string{"install", "golden-plugin/golden", "-a", "claude-code", "-a", "opencode", "--yes"}},
		{"install.json", []string{"install", "golden-plugin/golden", "-a", "claude-code", "-a", "opencode", "--yes", "--json"}},
		{"status.txt", []string{"status"}},
		{"status.json", []string{"status", "--json"}},
		{"doctor.txt", []string{"doctor"}},
		{"doctor.json", []string{"doctor", "--json"}},
		{"update.txt", []string{"update", "--yes"}},
		{"update.json", []string{"update", "--yes", "--json"}},
	}
	for _, s := range steps {
		out, err := executeOut(t, s.args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", s.args, err, out)
		}
		checkGolden(t, "user/"+s.name, normalize(out, repl))
	}

	a := newApp()
	for _, f := range []string{"sources.json", "installs.json"} {
		raw, err := os.ReadFile(filepath.Join(a.paths.StateDir, f))
		if err != nil {
			t.Fatal(err)
		}
		checkGolden(t, "user/state-"+f, normalize(string(raw), repl))
	}
	checkGolden(t, "user/home-claude.txt", normalize(treeListing(t, filepath.Join(home, ".claude")), repl))
	checkGolden(t, "user/home-opencode.txt", normalize(treeListing(t, filepath.Join(home, ".config", "opencode")), repl))
	raw, err := os.ReadFile(filepath.Join(home, ".claude.json"))
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, "user/claude.json", string(raw))

	for _, s := range []struct {
		name string
		args []string
	}{
		{"uninstall.txt", []string{"uninstall", "golden-plugin/golden:demo"}},
		{"uninstall.json", []string{"uninstall", "golden-plugin/golden", "--json"}},
		{"doctor-after.txt", []string{"doctor"}},
		{"remove.txt", []string{"remove", "golden-plugin"}},
	} {
		out, err := executeOut(t, s.args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", s.args, err, out)
		}
		checkGolden(t, "user/"+s.name, normalize(out, repl))
	}
	checkGolden(t, "user/home-claude-after.txt", normalize(treeListing(t, filepath.Join(home, ".claude")), repl))
	raw, _ = os.ReadFile(filepath.Join(home, ".claude.json"))
	checkGolden(t, "user/claude-after.json", string(raw))
}
