package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/maquina-app/equipr/internal/mcpmerge"
	"github.com/maquina-app/equipr/internal/model"
)

// MechanismConfig marks an install that merged a component into an agent's
// config file rather than copying/symlinking skill files (MCP servers).
const MechanismConfig Mechanism = "config"

// MCPConfigPath returns the agent's global MCP config file for a $HOME, per
// §5.
func (a *Agent) MCPConfigPath(home string) string {
	switch a.ID {
	case ClaudeCode:
		return filepath.Join(home, ".claude.json")
	case Codex:
		return filepath.Join(home, ".codex", "config.toml")
	case OpenCode:
		return filepath.Join(home, ".config", "opencode", "opencode.json")
	case Pi:
		return filepath.Join(home, ".config", "mcp", "mcp.json")
	default:
		return ""
	}
}

// InstallMCP merges an MCP server entry into the agent's MCP config for scope,
// preserving every unrelated byte, and returns a placement for the
// InstallRecord. The merge itself is delegated to mcpmerge.
func (a *Agent) InstallMCP(scope Scope, entry model.MCPEntry) (*Installed, error) {
	path, err := a.MCPConfigPathIn(scope)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	var raw []byte
	if b, err := os.ReadFile(path); err == nil {
		raw = b
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	merged, err := a.mergeMCP(raw, entry)
	if err != nil {
		return nil, err
	}
	if err := writeConfigAtomic(path, merged); err != nil {
		return nil, err
	}
	return &Installed{
		AgentID:       a.ID,
		Component:     entry.Name,
		ComponentType: model.ComponentMCP,
		Mechanism:     MechanismConfig,
		Target:        path,
		SourcePath:    path,
	}, nil
}

// RemoveMCP removes an MCP server entry the agent's global MCP config, again
// as a targeted single-key deletion (every other byte preserved). It is a
// no-op if the server is not present or the config file does not exist.
func (a *Agent) RemoveMCP(scope Scope, name string) error {
	path, err := a.MCPConfigPathIn(scope)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}

	var out []byte
	switch a.ID {
	case ClaudeCode, Pi:
		out, err = mcpmerge.DeleteJSON(raw, "mcpServers."+mcpmerge.EscapeJSONPath(name))
	case OpenCode:
		out, err = mcpmerge.DeleteJSON(raw, "mcp."+mcpmerge.EscapeJSONPath(name))
	case Codex:
		out, err = mcpmerge.DeleteTOMLTable(raw, codexHeader(name))
	default:
		return fmt.Errorf("unknown agent %q", a.ID)
	}
	if err != nil {
		return err
	}
	return writeConfigAtomic(path, out)
}

// HasMCP reports whether the MCP config file at path declares the named server
// under this agent's root key — the exact key InstallMCP writes and RemoveMCP
// deletes. A bare text search is not enough: ~/.claude.json also holds
// per-project mcpServers maps, URLs, and paths, so a server's name routinely
// appears there after its own key is gone. A missing or unreadable file holds
// nothing.
func (a *Agent) HasMCP(path, name string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	switch a.ID {
	case ClaudeCode, Pi:
		return mcpmerge.HasJSON(raw, "mcpServers."+mcpmerge.EscapeJSONPath(name))
	case OpenCode:
		return mcpmerge.HasJSON(raw, "mcp."+mcpmerge.EscapeJSONPath(name))
	case Codex:
		return mcpmerge.HasTOMLTable(raw, codexHeader(name))
	default:
		return false
	}
}

// writeConfigAtomic replaces an agent's config file via a temp file in the same
// directory plus a rename, so an interrupted write can never leave the user
// with a truncated ~/.claude.json or config.toml. An existing file keeps its
// permissions; a new one is created 0600, since these files routinely hold
// tokens and other credentials.
func writeConfigAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	mode := os.FileMode(0o600)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	tmp, err := os.CreateTemp(dir, ".equipr-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, mode); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func (a *Agent) mergeMCP(raw []byte, entry model.MCPEntry) ([]byte, error) {
	switch a.ID {
	case ClaudeCode, Pi:
		v, err := claudeEntryJSON(entry)
		if err != nil {
			return nil, err
		}
		return mcpmerge.SetJSON(raw, "mcpServers."+mcpmerge.EscapeJSONPath(entry.Name), v)
	case OpenCode:
		v, err := opencodeEntryJSON(entry)
		if err != nil {
			return nil, err
		}
		return mcpmerge.SetJSON(raw, "mcp."+mcpmerge.EscapeJSONPath(entry.Name), v)
	case Codex:
		return mcpmerge.SetTOMLTable(raw, codexHeader(entry.Name), codexTableBody(entry))
	default:
		return nil, fmt.Errorf("unknown agent %q", a.ID)
	}
}

// claudeEntryJSON serializes an entry in the Claude-Code-compatible
// mcpServers shape (also used by Pi). command/args/env/url are emitted when
// non-empty; type is omitted (Claude Code infers stdio vs http from shape).
func claudeEntryJSON(entry model.MCPEntry) ([]byte, error) {
	e := map[string]any{}
	if entry.Command != "" {
		e["command"] = entry.Command
	}
	if len(entry.Args) > 0 {
		e["args"] = entry.Args
	}
	if len(entry.Env) > 0 {
		e["env"] = entry.Env
	}
	if entry.URL != "" {
		e["url"] = entry.URL
	}
	return json.Marshal(e)
}

// opencodeEntryJSON serializes an entry in OpenCode's mcp shape: an explicit
// type ("local"/"remote"), command as an array, env as "environment".
func opencodeEntryJSON(entry model.MCPEntry) ([]byte, error) {
	typ := entry.Type
	if typ == "" {
		if entry.URL != "" {
			typ = "remote"
		} else {
			typ = "local"
		}
	}
	e := map[string]any{"type": typ}
	switch typ {
	case "remote":
		if entry.URL != "" {
			e["url"] = entry.URL
		}
	default:
		cmd := []string{}
		if entry.Command != "" {
			cmd = append(cmd, entry.Command)
		}
		cmd = append(cmd, entry.Args...)
		e["command"] = cmd
		if len(entry.Env) > 0 {
			e["environment"] = entry.Env
		}
	}
	return json.Marshal(e)
}

// codexHeader builds the [mcp_servers.<name>] header for a server, quoting the
// name when it is not a legal TOML bare key so a dotted name (the reverse-DNS
// convention MCP registries use) declares one server rather than nested tables.
func codexHeader(name string) string {
	return "[mcp_servers." + mcpmerge.TomlKey(name) + "]"
}

// codexTableBody serializes an entry as the body of a
// [mcp_servers.<name>] table (hand-written TOML; pelletier is read-only).
func codexTableBody(entry model.MCPEntry) string {
	var lines []string
	if entry.Command != "" {
		lines = append(lines, "command = "+mcpmerge.TomlQuote(entry.Command))
	}
	if len(entry.Args) > 0 {
		quoted := make([]string, len(entry.Args))
		for i, a := range entry.Args {
			quoted[i] = mcpmerge.TomlQuote(a)
		}
		lines = append(lines, "args = ["+strings.Join(quoted, ", ")+"]")
	}
	if entry.URL != "" {
		lines = append(lines, "url = "+mcpmerge.TomlQuote(entry.URL))
	}
	if len(entry.Env) > 0 {
		pairs := make([]string, 0, len(entry.Env))
		for k, v := range entry.Env {
			pairs = append(pairs, mcpmerge.TomlQuote(k)+" = "+mcpmerge.TomlQuote(v))
		}
		sort.Strings(pairs)
		lines = append(lines, "env = { "+strings.Join(pairs, ", ")+" }")
	}
	return strings.Join(lines, "\n")
}
