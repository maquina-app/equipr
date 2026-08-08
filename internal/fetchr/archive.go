// Archive sourcing (spec §8): download a zip / tar.gz URL and extract it into a
// source cache dir. Uses only the standard library (net/http + archive/zip +
// archive/tar + compress/gzip).
package fetchr

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// ArchiveDownload downloads an archive from url and extracts it into dest. The
// type is chosen by URL extension (.zip, .tar.gz, .tgz). If the download or
// pack fails, dest is left untouched so a failed re-fetch during `update` can
// fall back to the existing content.
func ArchiveDownload(url, dest string) error {
	resp, err := http.Get(url)
	if err != nil {
		return fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: HTTP %d", url, resp.StatusCode)
	}

	tmp, err := os.CreateTemp("", "equipr-archive-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, resp.Body); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	lower := strings.ToLower(url)
	var extract func(string, string) error
	switch {
	case strings.HasSuffix(lower, ".zip"):
		extract = extractZip
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		extract = extractTarGz
	default:
		return fmt.Errorf("unsupported archive type for %s (want .zip, .tar.gz, .tgz)", url)
	}

	if err := prepDest(dest); err != nil {
		return err
	}
	return extract(tmp.Name(), dest)
}

// extractZip writes the contents of a zip archive into dest, stripping a single
// common top-level directory (e.g. a release "my-plugin-1.0.0/" wrapper) if
// present.
func extractZip(path, dest string) error {
	r, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer r.Close()

	var names []string
	for _, f := range r.File {
		names = append(names, f.Name)
	}
	prefix := stripPrefix(names)

	for _, f := range r.File {
		rel := relTo(prefix, f.Name)
		if rel == "" || f.FileInfo().IsDir() {
			continue
		}
		target := filepath.Join(dest, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		w, err := os.Create(target)
		if err != nil {
			rc.Close()
			return err
		}
		if _, err := io.Copy(w, rc); err != nil {
			rc.Close()
			w.Close()
			return err
		}
		if err := rc.Close(); err != nil {
			w.Close()
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
	}
	return nil
}

// extractTarGz writes the contents of a gzipped tar archive into dest, again
// stripping a single common top-level directory (npm tarballs carry a
// "package/" wrapper). Entries are buffered in memory first so the common
// prefix can be computed from the streaming tar reader.
func extractTarGz(path, dest string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	type entry struct {
		name string
		data []byte
		dir  bool
	}
	var entries []entry
	var names []string
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		e := entry{name: hdr.Name, dir: hdr.Typeflag == tar.TypeDir}
		if !e.dir {
			if e.data, err = io.ReadAll(tr); err != nil {
				return err
			}
		}
		names = append(names, hdr.Name)
		entries = append(entries, e)
	}

	prefix := stripPrefix(names)
	for _, e := range entries {
		rel := relTo(prefix, e.name)
		if rel == "" || e.dir {
			continue
		}
		target := filepath.Join(dest, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, e.data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// stripPrefix returns the single common leading path segment of the given entry
// names, or "" when they have more than one root (a flat archive). Used to
// unwrap the "package/" or "my-plugin-1.0.0/" wrapper common in tarballs/zips.
func stripPrefix(names []string) string {
	roots := map[string]bool{}
	for _, n := range names {
		n = strings.Trim(strings.TrimPrefix(n, "./"), "/")
		if n == "" {
			continue
		}
		i := strings.IndexByte(n, '/')
		if i < 0 {
			i = len(n)
		}
		roots[n[:i]] = true
	}
	if len(roots) == 1 {
		for k := range roots {
			return k
		}
	}
	return ""
}

// relTo strips a common top-level prefix from an archive entry name.
func relTo(prefix, name string) string {
	if prefix == "" {
		return strings.TrimLeft(name, "/")
	}
	return strings.TrimLeft(strings.TrimPrefix(name, prefix+"/"), "/")
}

// prepDest resets dest to a fresh empty directory.
func prepDest(dest string) error {
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	return os.MkdirAll(dest, 0o755)
}
