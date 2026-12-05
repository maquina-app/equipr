package fetchr

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// Regression guard for the fetch contract: both doc comments promise that on a
// failed download or extraction, dest is left untouched so a failed re-fetch
// during `update` can fall back to the existing content. `prepDest` used to
// wipe dest BEFORE extraction, so any mid-extract failure destroyed the
// previous content — and in `update`, an unloadable source aborted the whole
// run. Extraction must stage into a temp dir and swap only on success.
func TestFailedExtractionLeavesDestUntouched(t *testing.T) {
	for _, tc := range []struct {
		kind  string
		build func(*testing.T, string) string
	}{
		{"zip", escapingZip},
		{"tar.gz", escapingTarGz},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			archive := tc.build(t, "../Escaped.txt") // refuse mid-extract, after the first entry lands
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, err := os.ReadFile(archive)
				if err != nil {
					http.NotFound(w, r)
					return
				}
				w.Write(b)
			}))
			defer srv.Close()

			dest := filepath.Join(t.TempDir(), "cache", "sources", "s")
			if err := os.MkdirAll(dest, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dest, "previous.txt"), []byte("previous content"), 0o644); err != nil {
				t.Fatal(err)
			}

			if _, err := ArchiveDownload(srv.URL+"/evil", dest); err == nil {
				t.Fatalf("%s: hostile archive should fail", tc.kind)
			}
			raw, err := os.ReadFile(filepath.Join(dest, "previous.txt"))
			if err != nil {
				t.Fatalf("%s: previous content destroyed by the failed re-fetch: %v", tc.kind, err)
			}
			if string(raw) != "previous content" {
				t.Fatalf("%s: previous content corrupted: %q", tc.kind, raw)
			}
		})
	}
}

// A successful download+extract still replaces dest wholesale (the failed
// re-fetch contract is for failures only).
func TestSuccessfulExtractSwapsDest(t *testing.T) {
	archive := makeZip(t, "pkg", map[string]string{"plugin.json": `{"name":"x"}`})
	srv := httptest.NewServer(http.FileServer(http.Dir(filepath.Dir(archive))))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "cache", "sources", "s")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "stale.txt"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := ArchiveDownload(srv.URL+"/"+filepath.Base(archive), dest); err != nil {
		t.Fatalf("successful re-fetch: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "plugin.json")); err != nil {
		t.Errorf("fresh content missing after swap: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "stale.txt")); !os.IsNotExist(err) {
		t.Errorf("stale content survived a successful re-fetch: %v", err)
	}
}
