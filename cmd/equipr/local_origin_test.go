package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// DetectOrigin resolves any existing path it does not recognise to git, so
// pointing equipr at an ordinary directory used to fail with a raw
// `git clone: repository does not exist` — git phrasing a problem equipr
// already had enough information to name.
func TestAddRejectsUnusableLocalPaths(t *testing.T) {
	base := t.TempDir()

	plain := filepath.Join(base, "plaindir")
	os.MkdirAll(plain, 0o755)
	os.WriteFile(filepath.Join(plain, "x.txt"), []byte("hi"), 0o644)

	file := filepath.Join(base, "notes.txt")
	os.WriteFile(file, []byte("hi"), 0o644)

	archive := filepath.Join(base, "pkg.zip")
	os.WriteFile(archive, []byte("PK"), 0o644)

	cases := []struct {
		name   string
		origin string
		want   []string
	}{
		{"plain directory", plain, []string{"neither a git repository nor an npm package", "git init"}},
		{"a file", file, []string{"is a file, not a source"}},
		{"local archive", archive, []string{"local archive", "http(s) only"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fakeEnv(t)
			out, err := execute(t, "add", tc.origin)
			if err == nil {
				t.Fatalf("add %s should fail\n%s", tc.origin, out)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not mention %q", err, want)
				}
			}
			if strings.Contains(err.Error(), "git clone") {
				t.Errorf("the failure should be equipr's, not a raw git error: %v", err)
			}
		})
	}
}

// A local git repo and a local npm package dir are both legitimate sources and
// must still pass the check.
func TestAddAcceptsValidLocalSources(t *testing.T) {
	fakeEnv(t)
	repo := makeGitFixture(t)
	if _, err := execute(t, "add", repo); err != nil {
		t.Errorf("a local git repo must still be addable: %v", err)
	}

	pkg := t.TempDir()
	os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"p","version":"1.0.0"}`), 0o644)
	// npm pack may fail on this minimal fixture; only the pre-fetch check matters.
	if _, err := execute(t, "add", pkg); err != nil && strings.Contains(err.Error(), "neither a git repository") {
		t.Errorf("a package.json dir must pass the local-origin check: %v", err)
	}
}
