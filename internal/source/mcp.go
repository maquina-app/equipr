package source

import (
	"encoding/json"
	"os"

	"github.com/maquina-app/equipr/internal/model"
)

// mcpJSON is the mcp.json shape equipr reads from a plugin. AP uses mcp.json
// at plugin root (docs/ap-vs-marketplace.md §6.1); Claude Code may also carry
// servers here or inline in plugin.json.
type mcpJSON struct {
	MCPServers map[string]struct {
		Type    string            `json:"type"`
		Command string            `json:"command"`
		Args    []string          `json:"args"`
		URL     string            `json:"url"`
		Env     map[string]string `json:"env"`
	} `json:"mcpServers"`
}

// parseMCPServers reads an mcp.json file and returns its servers as entries.
// A missing or malformed file yields an empty slice (component-level isolation).
func parseMCPServers(path string) []model.MCPEntry {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var m mcpJSON
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	var out []model.MCPEntry
	for name, s := range m.MCPServers {
		out = append(out, model.MCPEntry{
			Name:    name,
			Type:    s.Type,
			Command: s.Command,
			Args:    s.Args,
			URL:     s.URL,
			Env:     s.Env,
		})
	}
	return out
}
