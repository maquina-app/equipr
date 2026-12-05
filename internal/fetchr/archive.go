// Archive sourcing (spec §8): download a zip / tar.gz URL and extract it into a
// source cache dir. Uses only the standard library (net/http + archive/zip +
// archive/tar + compress/gzip).
package fetchr

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// maxArchiveBytes caps both the download and the decompressed payload so a
// hostile or malformed archive cannot exhaust memory or disk.
const maxArchiveBytes = 512 << 20 // 512 MiB

// archiveClient bounds the fetch so a hung server cannot stall equipr forever.
var archiveClient = &http.Client{Timeout: 10 * time.Minute}

// ArchiveDownload downloads an archive from url and extracts it into dest,
// returning a short content digest of the downloaded bytes (the archive-digest
// tier of the version cascade). The type is chosen by magic bytes, falling back
// to the URL extension. If the download or extraction fails, dest is left
// untouched so a failed re-fetch during `update` can fall back to the existing
// content.
func ArchiveDownload(url, dest string) (string, error) {
	resp, err := archiveClient.Get(url)
	if err != nil {
		return "", fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download %s: HTTP %d", url, resp.StatusCode)
	}

	tmp, err := os.CreateTemp("", "equipr-archive-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, maxArchiveBytes+1))
	if err != nil {
		tmp.Close()
		return "", err
	}
	if n > maxArchiveBytes {
		tmp.Close()
		return "", fmt.Errorf("download %s: archive exceeds the %d byte limit", url, int64(maxArchiveBytes))
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	digest := "sha256:" + hex.EncodeToString(h.Sum(nil))[:12]

	// Dispatch on the file's magic bytes, falling back to the URL extension so a
	// mislabeled .zip/.tar.gz still extracts (spec §8: archive download).
	var extract func(string, string) error
	switch sniffArchive(tmp.Name()) {
	case "zip":
		extract = extractZip
	case "gzip":
		extract = extractTarGz
	default:
		lower := strings.ToLower(url)
		switch {
		case strings.HasSuffix(lower, ".zip"):
			extract = extractZip
		case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
			extract = extractTarGz
		default:
			return "", fmt.Errorf("unsupported archive type for %s (want .zip, .tar.gz, .tgz)", url)
		}
	}

	// Extract into a sibling staging dir first, then swap it into place. The
	// extraction path can fail for many reasons mid-stream (traversal refusal,
	// truncated archive, size caps), and failing after wiping dest would
	// violate the contract the re-fetch fallback relies on: dest must keep
	// its previous content unless the new one extracted completely.
	staged, err := stagedDirFor(dest)
	if err != nil {
		return "", err
	}
	if err := extract(tmp.Name(), staged); err != nil {
		os.RemoveAll(staged)
		return "", err
	}
	if err := swapStaged(dest, staged); err != nil {
		os.RemoveAll(staged)
		return "", err
	}
	return digest, nil
}

// stagedDirFor creates the staging dir for dest: a fresh sibling directory
// whose parent (dest's owner dir) is created first, since the fetcher can run
// into a cache layout where the sources dir does not exist yet.
func stagedDirFor(dest string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	return os.MkdirTemp(filepath.Dir(dest), filepath.Base(dest)+".extract-*")
}

// swapStaged replaces dest with the staged directory, which must be a sibling
// of dest so the rename stays on one filesystem.
func swapStaged(dest, staged string) error {
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	return os.Rename(staged, dest)
}

// sniffArchive inspects the leading bytes of an archive file and returns
// "zip", "gzip", or "". It is a cheap magic-number check (zip: PK\x03\x04,
// gzip: \x1f\x8b) used to tolerate mismatched Content-Type / URL extensions.
func sniffArchive(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	var b [4]byte
	n, _ := io.ReadFull(f, b[:])
	if n < 2 {
		return ""
	}
	if b[0] == 0x1f && b[1] == 0x8b {
		return "gzip"
	}
	if n >= 4 && b[0] == 'P' && b[1] == 'K' && b[2] == 0x03 && b[3] == 0x04 {
		return "zip"
	}
	return ""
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

	var written int64
	for _, f := range r.File {
		rel := relTo(prefix, f.Name)
		if rel == "" || f.FileInfo().IsDir() {
			continue
		}
		target, err := safeJoin(dest, rel)
		if err != nil {
			return err
		}
		written += int64(f.UncompressedSize64)
		if written > maxArchiveBytes {
			return fmt.Errorf("archive contents exceed the %d byte limit", int64(maxArchiveBytes))
		}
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
		mode os.FileMode
		reg  bool
	}
	var entries []entry
	var names []string
	var total int64
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		names = append(names, hdr.Name)
		// Only regular files are materialized. Symlinks, hardlinks, devices and
		// other exotic types are skipped rather than recreated: a plugin tree
		// has no legitimate need for them, and recreating them would let an
		// archive point into paths outside its own directory.
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		total += hdr.Size
		if total > maxArchiveBytes {
			return fmt.Errorf("archive contents exceed the %d byte limit", int64(maxArchiveBytes))
		}
		data, err := io.ReadAll(io.LimitReader(tr, maxArchiveBytes))
		if err != nil {
			return err
		}
		entries = append(entries, entry{name: hdr.Name, data: data, mode: hdr.FileInfo().Mode().Perm(), reg: true})
	}

	prefix := stripPrefix(names)
	for _, e := range entries {
		rel := relTo(prefix, e.name)
		if rel == "" || !e.reg {
			continue
		}
		target, err := safeJoin(dest, rel)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		if err := os.WriteFile(target, e.data, mode); err != nil {
			return err
		}
	}
	return nil
}

// safeJoin resolves an archive entry name against dest and rejects anything
// that would land outside it. Archive entries are attacker-controlled data: a
// name like "../../.claude/skills/evil/SKILL.md" would otherwise let a fetched
// archive write anywhere the user can (the "Zip Slip" class of bug).
func safeJoin(dest, rel string) (string, error) {
	if rel == "" {
		return "", fmt.Errorf("archive entry has an empty name")
	}
	rel = filepath.FromSlash(rel)
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, string(os.PathSeparator)) {
		return "", fmt.Errorf("archive entry %q is an absolute path", rel)
	}
	if vol := filepath.VolumeName(rel); vol != "" {
		return "", fmt.Errorf("archive entry %q is volume-qualified", rel)
	}
	cleanDest := filepath.Clean(dest)
	target := filepath.Join(cleanDest, rel)
	if target != cleanDest && !strings.HasPrefix(target, cleanDest+string(os.PathSeparator)) {
		return "", fmt.Errorf("archive entry %q escapes the destination directory", rel)
	}
	return target, nil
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

// prepDest resets dest to a fresh empty directory. No longer used by
// ArchiveDownload/NpmPack (they extract into a staged dir and swap), but kept
// for the traversal tests, which exercise the extractors directly.
func prepDest(dest string) error {
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	return os.MkdirAll(dest, 0o755)
}
