package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/maquina-app/equipr/internal/source"
)

// addAndInstall adds a fresh git AP fixture and installs its demo skill into
// claude-code, returning the fixture dir and the derived source ID.
func addAndInstall(t *testing.T) (origin, id string) {
	t.Helper()
	fakeEnv(t)
	origin = makeGitFixture(t)
	if out, err := execute(t, "add", origin); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	id = source.IDFromOrigin(origin)
	if out, err := execute(t, "install", id+"/demo", "--yes", "-a", "claude-code"); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	return origin, id
}

// Regression: the obsolete line told the user to run
// `equipr uninstall <plugin>/<component>`, but the syntax is
// <source>/<plugin>[:<component>] — the suggested command failed with exit 2.
// Run exactly what the report suggests.
func TestUpdateObsoleteHintIsARunnableCommand(t *testing.T) {
	origin, _ := addAndInstall(t)
	runGit(t, origin, "rm", "-rq", "skills/demo")
	runGit(t, origin, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", "drop demo")

	out, err := execute(t, "update")
	if err != nil {
		t.Fatalf("update: %v\n%s", err, out)
	}
	m := regexp.MustCompile("`equipr (uninstall [^`]+)`").FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no uninstall hint in obsolete report:\n%s", out)
	}
	if out, err := execute(t, strings.Fields(m[1])...); err != nil {
		t.Fatalf("suggested `equipr %s` failed (exit %d): %v\n%s", m[1], exitCodeFor(err), err, out)
	}
	if recs := readRecords(t); len(recs) != 0 {
		t.Errorf("suggested uninstall left %d record(s)", len(recs))
	}
}

// Regression: a held (refresh-failed) source was folded into the dry-run
// would-update count and missing from the normal summary entirely, and the
// run exited 0 — a script could not tell a source had not refreshed, where
// before the change the same run exited 1.
func TestUpdateRefreshFailedIsCountedAndExitsNonZero(t *testing.T) {
	origin, id := addAndInstall(t)
	runGit(t, origin, "rm", "-q", "plugin.json")
	runGit(t, origin, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", "break manifest")

	for _, tc := range []struct {
		args    []string
		summary string
	}{
		{[]string{"update", "--dry-run"}, "0 obsolete, 0 would-update, 1 refresh-failed"},
		{[]string{"update"}, "0 obsolete, 1 refresh-failed"},
	} {
		out, err := execute(t, tc.args...)
		if err == nil {
			t.Fatalf("%v: a held source must fail the run\n%s", tc.args, out)
		}
		if code := exitCodeFor(err); code != ExitError {
			t.Errorf("%v: exit %d, want %d", tc.args, code, ExitError)
		}
		if !strings.Contains(err.Error(), id) {
			t.Errorf("%v: error does not name the held source %q: %v", tc.args, id, err)
		}
		if !strings.Contains(out, "refresh-failed  "+id+"/demo") {
			t.Errorf("%v: no refresh-failed line:\n%s", tc.args, out)
		}
		if !strings.Contains(out, tc.summary) {
			t.Errorf("%v: summary missing %q:\n%s", tc.args, tc.summary, out)
		}
	}
	if recs := readRecords(t); len(recs) != 1 {
		t.Errorf("held source's record must be kept, got %d records", len(recs))
	}
}

// The obsolete hint must target the scope the update ran in: a project-scope
// record is invisible to a user-scope uninstall, so a hint without
// --scope/--root failed with "not installed".
func TestUpdateObsoleteHintKeepsProjectScope(t *testing.T) {
	fakeEnv(t)
	origin := makeGitFixture(t)
	if out, err := execute(t, "add", origin); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	id := source.IDFromOrigin(origin)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if out, err := execute(t, "install", id+"/demo", "--scope", "project", "--root", root, "-a", "claude-code", "--yes"); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	runGit(t, origin, "rm", "-rq", "skills/demo")
	runGit(t, origin, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", "drop demo")

	out, err := execute(t, "update", "--scope", "project", "--root", root)
	if err != nil {
		t.Fatalf("update: %v\n%s", err, out)
	}
	m := regexp.MustCompile("`equipr (uninstall [^`]+)`").FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no uninstall hint in obsolete report:\n%s", out)
	}
	if out, err := execute(t, strings.Fields(m[1])...); err != nil {
		t.Fatalf("suggested `equipr %s` failed (exit %d): %v\n%s", m[1], exitCodeFor(err), err, out)
	}
	if _, err := os.Stat(filepath.Join(root, ".claude", "skills", "demo")); !os.IsNotExist(err) {
		t.Errorf("suggested uninstall left the project skill in place: %v", err)
	}
}

func TestShellArg(t *testing.T) {
	for in, want := range map[string]string{
		"/tmp/proj":       "/tmp/proj",
		"/tmp/my proj":    "'/tmp/my proj'",
		"/tmp/it's":       `'/tmp/it'\''s'`,
		"/tmp/$HOME/x;rm": "'/tmp/$HOME/x;rm'",
	} {
		if got := shellArg(in); got != want {
			t.Errorf("shellArg(%q) = %s, want %s", in, got, want)
		}
	}
}
