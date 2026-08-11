package ui

import (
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
