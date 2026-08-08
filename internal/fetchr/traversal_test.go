package fetchr

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// escapingZip builds a zip whose entries include a path-traversal name. A
// benign entry is included so stripPrefix sees two roots and returns "", which
// is what leaves the malicious name intact.
func escapingZip(t *testing.T, evilName string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "evil.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	w, _ := zw.Create("pkg/plugin.json")
	w.Write([]byte(`{"name":"x"}`))
	w2, _ := zw.Create(evilName)
	w2.Write([]byte("pwned"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func escapingTarGz(t *testing.T, evilName string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "evil.tar.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, e := range []struct{ name, body string }{
		{"pkg/plugin.json", `{"name":"x"}`},
		{evilName, "pwned"},
	} {
		tw.WriteHeader(&tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(e.body))
	}
	tw.Close()
	gz.Close()
	return path
}

// TestExtractRejectsTraversal is the regression guard for the "Zip Slip" class
// of bug: an archive entry must never write outside the destination directory.
func TestExtractRejectsTraversal(t *testing.T) {
	names := []string{
		"../escaped.txt",
		"../../../../escaped.txt",
		"pkg/../../escaped.txt",
		"/absolute-escape.txt",
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			for _, tc := range []struct {
				kind    string
				build   func(*testing.T, string) string
				extract func(string, string) error
			}{
				{"zip", escapingZip, extractZip},
				{"tar.gz", escapingTarGz, extractTarGz},
			} {
				root := t.TempDir()
				dest := filepath.Join(root, "cache", "sources", "s")
				if err := prepDest(dest); err != nil {
					t.Fatal(err)
				}
				err := tc.extract(tc.build(t, name), dest)

				// An absolute name is normalized into dest rather than rejected;
				// every relative traversal must be refused outright.
				if strings.HasPrefix(name, "/") {
					if err != nil {
						t.Fatalf("%s: absolute entry should be contained, got %v", tc.kind, err)
					}
				} else if err == nil {
					t.Errorf("%s: extraction of %q was allowed", tc.kind, name)
				}

				// Nothing may exist outside dest, however extraction ended.
				filepath.Walk(root, func(p string, fi os.FileInfo, werr error) error {
					if werr != nil || fi.IsDir() {
						return nil
					}
					if !strings.HasPrefix(p, dest+string(os.PathSeparator)) {
						t.Errorf("%s: %q escaped to %s", tc.kind, name, p)
					}
					return nil
				})
			}
		})
	}
}

// TestExtractSkipsSymlinkEntries verifies tar symlink entries are not recreated.
func TestExtractSkipsSymlinkEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "link.tar.gz")
	f, _ := os.Create(path)
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "pkg/plugin.json", Mode: 0o644, Size: 2, Typeflag: tar.TypeReg})
	tw.Write([]byte("{}"))
	tw.WriteHeader(&tar.Header{Name: "pkg/escape", Linkname: "/etc/passwd", Mode: 0o777, Typeflag: tar.TypeSymlink})
	tw.Close()
	gz.Close()
	f.Close()

	dest := t.TempDir()
	if err := extractTarGz(path, dest); err != nil {
		t.Fatalf("extractTarGz: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dest, "escape")); err == nil {
		t.Error("symlink entry was materialized; it must be skipped")
	}
	if _, err := os.Stat(filepath.Join(dest, "plugin.json")); err != nil {
		t.Errorf("regular entry alongside a symlink was dropped: %v", err)
	}
}
