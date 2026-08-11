package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/huh"
)

// A multi-select whose options all default to unselected made the common case
// a silent no-op: huh submits on enter and toggles on space, so a user who
// pressed enter installed nothing. Every option must come back pre-checked.
//
// huh.Option keeps its selected flag unexported, so the assertion compares
// against a known-selected option value (the struct is comparable).
func TestAllSelectedPreChecksEveryOption(t *testing.T) {
	labels := []string{"skill demo", "command build", "mcp server"}
	opts := allSelected(labels)
	if len(opts) != len(labels) {
		t.Fatalf("got %d options, want %d", len(opts), len(labels))
	}
	for i, label := range labels {
		want := huh.NewOption(label, label).Selected(true)
		if opts[i] != want {
			t.Errorf("option %d = %#v, want a selected option for %q", i, opts[i], label)
		}
		if opts[i] == huh.NewOption(label, label) {
			t.Errorf("option %d (%q) is still unselected by default", i, label)
		}
	}
}

// The helper test above covers allSelected in isolation; this covers the
// composed field. huh's Value/Accessor re-derives selection from the bound
// slice, which is empty here, so a builder chain that lost the pre-checking
// would still compile and still render — just with nothing checked, and enter
// would install nothing.
func TestMultiSelectRendersEveryOptionChecked(t *testing.T) {
	labels := []string{"claude-code (configured, on PATH)", "codex (configured)", "pi (on PATH)"}
	var picked []string
	m := multiSelect("Install into which agents?", "space toggles", labels, &picked)
	m.Init()

	view := m.View()
	if got := strings.Count(view, "✓"); got != len(labels) {
		t.Errorf("%d option(s) rendered as checked, want %d:\n%s", got, len(labels), view)
	}
	for _, label := range labels {
		if !strings.Contains(view, label) {
			t.Errorf("option %q missing from the prompt:\n%s", label, view)
		}
	}
}
