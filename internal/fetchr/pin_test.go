package fetchr

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func headOf(t *testing.T, dir, rev string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", rev).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func commitFile(t *testing.T, dir, body string) string {
	t.Helper()
	os.WriteFile(filepath.Join(dir, "f.txt"), []byte(body), 0o644)
	git(t, dir, "add", ".")
	git(t, dir, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", body)
	return headOf(t, dir, "HEAD")
}

// pinnedRepo has v1 (lightweight tag), v1-annotated, a "release/1" branch
// (a ref with a slash), and main one commit ahead of all of them.
func pinnedRepo(t *testing.T) (dir, v1, v2 string) {
	t.Helper()
	dir = initRepo(t)
	v1 = commitFile(t, dir, "one")
	git(t, dir, "tag", "v1")
	git(t, dir, "-c", "user.email=t@e.dev", "-c", "user.name=t", "tag", "-a", "v1-annotated", "-m", "a")
	git(t, dir, "branch", "release/1")
	v2 = commitFile(t, dir, "two")
	return dir, v1, v2
}

func TestGitFetchRef(t *testing.T) {
	repo, v1, v2 := pinnedRepo(t)
	cases := map[string]string{
		"v1":           v1,
		"v1-annotated": v1,
		"release/1":    v1,
		"main":         v2,
		v1:             v1,
		v1[:9]:         v1,
	}
	for ref, want := range cases {
		t.Run(ref, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "tree")
			got, err := GitFetchRef(repo, ref, dest)
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("sha %s, want %s", got, want)
			}
			body, _ := os.ReadFile(filepath.Join(dest, "f.txt"))
			if want == v1 && string(body) != "one" {
				t.Errorf("content %q", body)
			}
		})
	}
	if _, err := GitFetchRef(repo, "no-such-ref", filepath.Join(t.TempDir(), "tree")); err == nil {
		t.Error("want error for an unknown ref")
	}
}

func TestGitLsRemote(t *testing.T) {
	repo, v1, v2 := pinnedRepo(t)
	for ref, want := range map[string]string{"v1": v1, "v1-annotated": v1, "release/1": v1, "main": v2, v1: "", "gone": ""} {
		got, err := GitLsRemote(repo, ref)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("ls-remote %s = %q, want %q", ref, got, want)
		}
	}
}

func TestFetchPinnedReusesEntry(t *testing.T) {
	repo, v1, _ := pinnedRepo(t)
	sources := t.TempDir()
	sha, dir, err := FetchPinned(sources, "demo", repo, "v1")
	if err != nil {
		t.Fatal(err)
	}
	if sha != v1 || dir != filepath.Join(sources, "demo@"+v1[:12]) {
		t.Fatalf("got %s %s", sha, dir)
	}
	// A marker proves the second fetch reused the entry instead of replacing it.
	os.WriteFile(filepath.Join(dir, "marker"), nil, 0o644)
	if _, dir2, err := FetchPinned(sources, "demo", repo, v1); err != nil || dir2 != dir {
		t.Fatalf("second fetch: %s %v", dir2, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "marker")); err != nil {
		t.Error("existing entry was replaced")
	}
	entries, _ := os.ReadDir(sources)
	if len(entries) != 1 {
		t.Errorf("temp dirs left behind: %v", entries)
	}
}
