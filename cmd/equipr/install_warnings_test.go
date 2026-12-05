package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maquina-app/equipr/internal/model"
)

// Regression: `install --agent a,b` where only a is present used to install
// into a and say nothing about b — the "it only worked for one of my agents"
// bug. A requested agent that matched nothing must produce a visible warning
// on stderr (and stay out of --json stdout).
func TestInstallWarnsAboutSkippedAgents(t *testing.T) {
	home := fakeEnvWithAgents(t, false) // no PATH binaries; no agent dirs
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	fixture, plugin := skillFixture(t)
	writeSource(t, "demo", []*model.Plugin{plugin}, fixture)

	stderr := &strings.Builder{}
	_, err := runCLI(t, stderr, "install", "demo/demo", "--yes", "-a", "claude-code,codex")
	if err != nil {
		t.Fatalf("install with a partial agent list: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr.String(), "skipping requested agent") ||
		!strings.Contains(stderr.String(), "codex") {
		t.Errorf("missing warning for skipped codex:\n%s", stderr)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "demo")); err != nil {
		t.Errorf("claude-code target missing after partial list install: %v", err)
	}
}
