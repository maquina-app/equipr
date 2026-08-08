package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/maquina-app/equipr/internal/model"
)

// TestResultsGoToStdout guards a regression where every command's text output
// went to stderr: cobra's cmd.Print/Printf family writes to OutOrStderr by
// design, so `equipr list > file` produced an empty file. Results belong on
// stdout; only progress and diagnostics belong on stderr.
func TestResultsGoToStdout(t *testing.T) {
	home := fakeEnv(t)
	writeSource(t, "src", []*model.Plugin{{
		SourceID: "src", Name: "demo", Version: "1.0.0", SourceDir: ".",
	}}, home)

	for _, tc := range []struct {
		name, want string
		args       []string
	}{
		{"list", "src", []string{"list"}},
		{"list-source", "demo", []string{"list", "src"}},
		{"show", "demo", []string{"show", "src/demo"}},
		{"status", "No installs recorded", []string{"status"}},
		{"doctor", "No issues found", []string{"doctor"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// executeOut discards stderr, so anything returned came from stdout.
			out, err := executeOut(t, tc.args...)
			if err != nil {
				t.Fatalf("%v: %v", tc.args, err)
			}
			if !strings.Contains(out, tc.want) {
				t.Errorf("stdout = %q, want it to contain %q", out, tc.want)
			}
		})
	}
}

// TestJSONStdoutIsCleanlyParseable verifies --json output is not polluted by
// the progress lines that share the terminal.
func TestJSONStdoutIsCleanlyParseable(t *testing.T) {
	home := fakeEnv(t)
	writeSource(t, "src", []*model.Plugin{{
		SourceID: "src", Name: "demo", Version: "1.0.0", SourceDir: ".",
	}}, home)

	out, err := executeOut(t, "list", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Errorf("stdout is not pure JSON: %q", out)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Errorf("stdout did not parse as JSON: %v (%q)", err, out)
	}
}
