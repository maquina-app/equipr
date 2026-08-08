package fetchr

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestNpmPack packs a local directory (no network) and verifies the tarball is
// extracted with the npm "package/" wrapper stripped. It is skipped when the
// npm binary is unavailable.
func TestNpmPack(t *testing.T) {
	if _, err := exec.LookPath("npm"); err != nil {
		t.Skip("npm not installed; skipping")
	}

	// A local package dir: package.json (required by npm) + AP plugin content.
	pkg := t.TempDir()
	writeTestFile(t, filepath.Join(pkg, "package.json"), `{"name":"demo","version":"1.0.0"}`)
	writeTestFile(t, filepath.Join(pkg, "plugin.json"), `{"name":"demo","version":"1.0.0"}`)
	writeTestFile(t, filepath.Join(pkg, "skills", "demo", "SKILL.md"), "# demo\nv1\n")

	dest := t.TempDir()
	if err := NpmPack(pkg, dest); err != nil {
		t.Fatalf("NpmPack: %v", err)
	}

	for _, rel := range []string{"plugin.json", "skills/demo/SKILL.md"} {
		if _, err := os.Stat(filepath.Join(dest, rel)); err != nil {
			t.Errorf("extracted %s missing: %v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dest, "package")); err == nil {
		t.Error("npm package/ wrapper was not stripped")
	}
}

func TestNpmPackFailureLeavesDest(t *testing.T) {
	if _, err := exec.LookPath("npm"); err != nil {
		t.Skip("npm not installed; skipping")
	}
	dest := t.TempDir()
	writeTestFile(t, filepath.Join(dest, "keep"), "x")
	// A spec that cannot pack (nonexistent package) must not wipe dest.
	if err := NpmPack("equipr-this-package-does-not-exist-12345", dest); err == nil {
		t.Fatal("expected error for nonexistent npm spec")
	}
	if _, err := os.Stat(filepath.Join(dest, "keep")); err != nil {
		t.Errorf("dest was wiped on failed npm pack: %v", err)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
