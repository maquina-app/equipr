package ui

import (
	"strings"
	"testing"

	"github.com/maquina-app/equipr/internal/agent"
)

// A picker whose options all default to unselected made the common case a
// silent no-op: huh submits on enter and toggles on space, so a user who
// pressed enter installed nothing.
//
// huh.Option keeps its selected flag unexported, so the assertion compares
// against a known-selected option value (the struct is comparable).
func TestAllCheckedMarksEveryLabel(t *testing.T) {
	labels := []string{"skill demo", "command build", "mcp server"}
	got := allChecked(labels)
	if len(got) != len(labels) {
		t.Fatalf("got %d choices, want %d", len(got), len(labels))
	}
	for i, label := range labels {
		if got[i].label != label || !got[i].checked {
			t.Errorf("choice %d = %+v, want a checked choice for %q", i, got[i], label)
		}
	}
}

// The helper test above covers allChecked in isolation; this covers the
// composed field. huh's Value/Accessor re-derives selection from the bound
// slice, which is empty here, so a builder chain that lost the pre-checking
// would still compile and still render — just with nothing checked, and enter
// would install nothing.
func TestMultiSelectRendersEveryOptionChecked(t *testing.T) {
	labels := []string{"claude-code (configured, on PATH)", "codex (configured)", "pi (on PATH)"}
	var picked []string
	m := multiSelect("Install into which agents?", "space toggles", allChecked(labels), &picked)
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

// A config directory outlives an uninstalled agent, so pre-checking it pushes
// skills into a directory nothing reads. Only agents whose binary is on $PATH
// start checked.
func TestSelectAgentsChecksOnlyInstalledAgents(t *testing.T) {
	present := []agent.Presence{
		{Agent: mustAgent(t, agent.ClaudeCode), ConfigDir: "/h/.claude", BinaryPath: "/usr/bin/claude"},
		{Agent: mustAgent(t, agent.Codex), ConfigDir: "/h/.codex"},
		{Agent: mustAgent(t, agent.Pi), BinaryPath: "/usr/bin/pi"},
	}
	view := renderAgentPicker(t, present)

	if !strings.Contains(view, "codex (configured)") {
		t.Errorf("a config-only agent must still be listed:\n%s", view)
	}
	if got, want := strings.Count(view, "✓"), 2; got != want {
		t.Errorf("%d checked row(s), want %d (claude-code and pi, not codex):\n%s", got, want, view)
	}
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, "codex") && strings.Contains(line, "✓") {
			t.Errorf("codex is config-only and must not be pre-checked: %q", line)
		}
	}
}

// If nothing is on $PATH there is nothing to prefer, and a picker with no
// checked rows makes enter a silent no-op — the exact bug pre-checking exists
// to prevent. Fall back to checking everything.
func TestSelectAgentsChecksAllWhenNoneAreOnPath(t *testing.T) {
	present := []agent.Presence{
		{Agent: mustAgent(t, agent.ClaudeCode), ConfigDir: "/h/.claude"},
		{Agent: mustAgent(t, agent.Codex), ConfigDir: "/h/.codex"},
	}
	if got, want := strings.Count(renderAgentPicker(t, present), "✓"), 2; got != want {
		t.Errorf("%d checked row(s), want all %d", got, want)
	}
}

// renderAgentPicker renders the real agent prompt, which is the only way to
// observe huh's selection state from outside the package.
func renderAgentPicker(t *testing.T, present []agent.Presence) string {
	t.Helper()
	choices, _ := agentChoices(present)
	var picked []string
	m := multiSelect("Install into which agents?", "d", choices, &picked)
	m.Init()
	return m.View()
}

func mustAgent(t *testing.T, id agent.ID) *agent.Agent {
	t.Helper()
	a, err := agent.ByID(id)
	if err != nil {
		t.Fatal(err)
	}
	return a
}
