package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/state"
)

func TestRunWritesRecords(t *testing.T) {
	home := t.TempDir()
	// presence of agent config dirs makes them detectable
	for _, d := range []string{".claude", ".codex", ".config/opencode", ".pi/agent"} {
		os.MkdirAll(filepath.Join(home, d), 0o755)
	}

	// plugin source dir
	srcDir := t.TempDir()
	skillDir := filepath.Join(srcDir, "skills", "demo")
	os.MkdirAll(skillDir, 0o755)
	os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# demo\n"), 0o644)

	st := state.NewStore(filepath.Join(home, ".local", "state", "equipr", "equipr.lock"),
		filepath.Join(home, ".local", "state", "equipr", "installs.json"))

	agents, err := agent.DetectByIDs(home, []agent.ID{agent.ClaudeCode, agent.Codex, agent.OpenCode, agent.Pi})
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 4 {
		t.Fatalf("detected %d agents, want 4", len(agents))
	}

	plugin := &model.Plugin{Name: "demo", SourceID: "test"}
	res, err := Run(Params{
		Home:       home,
		State:      st,
		Agents:     agents,
		Components: []model.Component{{Type: model.ComponentSkill, Name: "demo", Path: "skills/demo"}},
		SourceID:   "test",
		Plugin:     plugin,
		SourceDir:  srcDir,
	})
	if err != nil {
		t.Fatal(err)
	}

	// each of 4 agents got a record
	agentsSeen := map[string]bool{}
	for _, r := range res.Records {
		agentsSeen[r.Agent] = true
	}
	for _, want := range []string{"claude-code", "codex", "opencode", "pi"} {
		if !agentsSeen[want] {
			t.Errorf("no record for %s", want)
		}
	}

	// persisted
	persisted, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(persisted) != 4 {
		t.Fatalf("persisted %d records, want 4", len(persisted))
	}

	// reinstall into all agents again must not duplicate
	if _, err := Run(Params{
		Home:       home,
		State:      st,
		Agents:     agents,
		Components: []model.Component{{Type: model.ComponentSkill, Name: "demo", Path: "skills/demo"}},
		SourceID:   "test",
		Plugin:     plugin,
		SourceDir:  srcDir,
	}); err != nil {
		t.Fatal(err)
	}
	after, _ := st.Load()
	if len(after) != 4 {
		t.Fatalf("after reinstall records = %d, want 4 (no duplicates)", len(after))
	}
}

// TestRunMCP verifies an MCP server component merges into each agent's config
// file and a record is written for each.
func TestRunMCP(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{".claude", ".codex", ".config/opencode", ".pi/agent"} {
		os.MkdirAll(filepath.Join(home, d), 0o755)
	}

	st := state.NewStore(filepath.Join(home, ".local", "state", "equipr", "equipr.lock"),
		filepath.Join(home, ".local", "state", "equipr", "installs.json"))
	agents, err := agent.DetectByIDs(home, []agent.ID{agent.ClaudeCode, agent.Codex, agent.OpenCode, agent.Pi})
	if err != nil {
		t.Fatal(err)
	}

	plugin := &model.Plugin{
		Name:     "demo",
		SourceID: "test",
		MCPServers: []model.MCPEntry{
			{Name: "my-server", Command: "bun", Args: []string{"x", "srv"}},
		},
	}
	res, err := Run(Params{
		Home:       home,
		State:      st,
		Agents:     agents,
		Components: []model.Component{{Type: model.ComponentMCP, Name: "my-server"}},
		SourceID:   "test",
		Plugin:     plugin,
		SourceDir:  t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Records) != 4 {
		t.Fatalf("records = %d, want 4", len(res.Records))
	}

	// every agent's config file should now contain the merged entry
	for _, a := range agents {
		raw, err := os.ReadFile(a.MCPConfigPath(home))
		if err != nil {
			t.Fatalf("read %s: %v", a.MCPConfigPath(home), err)
		}
		if !strings.Contains(string(raw), "my-server") && a.ID != agent.Codex {
			t.Errorf("%s config missing my-server: %s", a.ID, raw)
		}
		if a.ID == agent.Codex && !strings.Contains(string(raw), "mcp_servers.my-server") {
			t.Errorf("codex config missing table: %s", raw)
		}
	}
}
