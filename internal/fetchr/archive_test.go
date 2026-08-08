package fetchr

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// makeTarGz builds a gzipped tar archive wrapping files under a single top dir
// named "package/" (mimicking an npm / release tarball).
func makeTarGz(t *testing.T, wrapper string, files map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.tar.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: wrapper + "/", Mode: 0o755, Typeflag: tar.TypeDir})
	for rel, content := range files {
		hdr := &tar.Header{Name: wrapper + "/" + rel, Mode: 0o644, Size: int64(len(content)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	tw.Close()
	gz.Close()
	f.Close()
	return path
}

// makeZip builds a zip archive wrapping files under a single top dir.
func makeZip(t *testing.T, wrapper string, files map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for rel, content := range files {
		w, err := zw.Create(wrapper + "/" + rel)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	zw.Close()
	f.Close()
	return path
}

var archiveFiles = map[string]string{
	"plugin.json":          `{"name":"demo","version":"1.0.0"}`,
	"skills/demo/SKILL.md": "# demo\nv1\n",
}

func TestArchiveDownload(t *testing.T) {
	for _, ext := range []string{"zip", "tar.gz"} {
		t.Run(ext, func(t *testing.T) {
			var archive string
			if ext == "zip" {
				archive = makeZip(t, "demo-1.0.0", archiveFiles)
			} else {
				archive = makeTarGz(t, "package", archiveFiles)
			}
			srv := httptest.NewServer(http.FileServer(http.Dir(filepath.Dir(archive))))
			defer srv.Close()

			dest := t.TempDir()
			digest, err := ArchiveDownload(srv.URL+"/"+filepath.Base(archive), dest)
			if err != nil {
				t.Fatalf("ArchiveDownload: %v", err)
			}
			if !strings.HasPrefix(digest, "sha256:") {
				t.Errorf("expected an archive digest, got %q", digest)
			}

			// The single top-level wrapper must be stripped.
			for rel := range archiveFiles {
				if _, err := os.Stat(filepath.Join(dest, rel)); err != nil {
					t.Errorf("extracted %s missing for %s: %v", rel, ext, err)
				}
			}
			// No stray "package" or "demo-1.0.0" wrapper dir.
			for _, wrap := range []string{"package", "demo-1.0.0"} {
				if _, err := os.Stat(filepath.Join(dest, wrap)); err == nil {
					t.Errorf("wrapper dir %q was not stripped", wrap)
				}
			}
		})
	}
}

func TestArchiveDownloadFailureLeavesDest(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()

	dest := t.TempDir()
	// Pre-existing content must survive a failed (404) download.
	if err := os.WriteFile(filepath.Join(dest, "keep"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ArchiveDownload(srv.URL+"/nope.zip", dest); err == nil {
		t.Fatal("expected error for 404 download")
	}
	if _, err := os.Stat(filepath.Join(dest, "keep")); err != nil {
		t.Errorf("dest was wiped on failed download: %v", err)
	}
}

// TestArchiveMagicSniff verifies a mislabeled URL extension is overridden by the
// archive's magic bytes (a .zip served as .tar.gz and vice versa).
func TestArchiveMagicSniff(t *testing.T) {
	cases := []struct {
		ext  string
		make func(t *testing.T) string
	}{
		{"zip", func(t *testing.T) string { return makeZip(t, "pkg", archiveFiles) }},
		{"tar.gz", func(t *testing.T) string { return makeTarGz(t, "package", archiveFiles) }},
	}
	for _, tc := range cases {
		t.Run(tc.ext, func(t *testing.T) {
			archive := tc.make(t)
			// Serve a COPY of the archive under the WRONG extension so the file
			// exists but the URL lies about its type (forces magic-byte sniffing).
			wrongName := "bundle.zip"
			if tc.ext == "zip" {
				wrongName = "bundle.tar.gz"
			}
			wrong := filepath.Join(filepath.Dir(archive), wrongName)
			raw, err := os.ReadFile(archive)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(wrong, raw, 0o644); err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.FileServer(http.Dir(filepath.Dir(archive))))
			defer srv.Close()
			dest := t.TempDir()
			if _, err := ArchiveDownload(srv.URL+"/"+wrongName, dest); err != nil {
				t.Fatalf("ArchiveDownload with mislabeled ext: %v", err)
			}
			for rel := range archiveFiles {
				if _, err := os.Stat(filepath.Join(dest, rel)); err != nil {
					t.Errorf("extracted %s missing: %v", rel, err)
				}
			}
		})
	}
}
