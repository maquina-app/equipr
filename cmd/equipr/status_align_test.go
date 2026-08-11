package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/state"
)

// The status table used fixed column widths, so any value wider than its slot
// shoved every column right of it out of alignment — and real plugin names are
// routinely wider than the guess. Columns must be sized from the rows.
func TestStatusColumnsAlign(t *testing.T) {
	home := fakeEnv(t)
	long := &model.Plugin{Name: "spec-driven-development", Version: "1.4.0", SourceDir: "."}
	writeSource(t, "rails-claude-code", []*model.Plugin{long}, "")

	for _, name := range []string{"spec-driven-development", "sdd-init"} {
		target := filepath.Join(home, ".claude", "skills", name)
		writeRecord(t, &state.InstallRecord{
			SourceID: "rails-claude-code", Plugin: "spec-driven-development",
			Component: name, ComponentType: model.ComponentSkill,
			Agent: "claude-code", Mechanism: "copy", Target: target, SourcePath: target,
		})
	}

	out, err := execute(t, "status")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 3 {
		t.Fatalf("expected a header and two rows:\n%s", out)
	}

	// Every row's final column must begin where the header's does. Under the
	// old fixed widths the long row started its TARGET several columns late.
	want := strings.Index(lines[0], "TARGET")
	if want < 0 {
		t.Fatalf("no TARGET header:\n%s", out)
	}
	for _, line := range lines[1:] {
		got := strings.Index(line, filepath.Join(home, ".claude"))
		if got != want {
			t.Errorf("target column starts at %d, header at %d:\n%s", got, want, line)
		}
	}

	// Columns are separated, never run together.
	for _, line := range lines[1:] {
		if strings.Contains(line, "claude-codecopy") || !strings.Contains(line, "  ") {
			t.Errorf("columns not separated: %q", line)
		}
	}
}
