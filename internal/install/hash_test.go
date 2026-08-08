package install

import (
	"os"
	"path/filepath"
	"testing"
)

// TestHashDetectsRename guards the §10.3 conflict check: hashing file contents
// alone made a rename invisible, because the concatenated bytes were identical.
func TestHashDetectsRename(t *testing.T) {
	dir := t.TempDir()
	mkdir := filepath.Join(dir, "skill")
	os.MkdirAll(mkdir, 0o755)
	os.WriteFile(filepath.Join(mkdir, "SKILL.md"), []byte("body"), 0o644)
	os.WriteFile(filepath.Join(mkdir, "a.md"), []byte("x"), 0o644)
	before := hashOf(mkdir)

	os.Rename(filepath.Join(mkdir, "a.md"), filepath.Join(mkdir, "b.md"))
	if after := hashOf(mkdir); after == before {
		t.Error("rename did not change the hash")
	}
}

// TestHashDetectsAddedEmptyFile — another change invisible to content-only hashing.
func TestHashDetectsAddedEmptyFile(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("body"), 0o644)
	before := hashOf(dir)
	os.WriteFile(filepath.Join(dir, "empty.md"), nil, 0o644)
	if after := hashOf(dir); after == before {
		t.Error("added empty file did not change the hash")
	}
}

// TestHashMatchesLegacyRecords verifies records written by an older equipr
// (bare hex, content-only) are still recognized, so upgrading does not make
// every installed target look locally modified.
func TestHashMatchesLegacyRecords(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("body"), 0o644)

	legacy, ok := legacyHash(dir)
	if !ok {
		t.Fatal("legacyHash failed")
	}
	if !hashMatches(legacy, dir) {
		t.Error("a legacy bare-hex record was reported as modified")
	}
	if !hashMatches(hashOf(dir), dir) {
		t.Error("a current-scheme record was reported as modified")
	}
	os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("edited"), 0o644)
	if hashMatches(legacy, dir) {
		t.Error("an edited target still matched its legacy hash")
	}
}

// TestHashCommandRenameStillMatches: a command is installed under a different
// filename than its source (commands/x.md -> x/SKILL.md), so a single file must
// hash by content only or every command would look modified.
func TestHashCommandRenameStillMatches(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "commands", "hello.md")
	dst := filepath.Join(dir, "hello", "SKILL.md")
	os.MkdirAll(filepath.Dir(src), 0o755)
	os.MkdirAll(filepath.Dir(dst), 0o755)
	os.WriteFile(src, []byte("# hello"), 0o644)
	os.WriteFile(dst, []byte("# hello"), 0o644)
	if !hashMatches(hashOf(src), dst) {
		t.Error("an installed command did not match the hash of its source file")
	}
}
