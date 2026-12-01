package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/maquina-app/equipr/internal/model"
)

const (
	claudeBefore = `{
  "mcpServers": {
    "existing": {
      "command": "node",
      "args": ["a.js"]
    }
  },
  "topLevel": {
    "keep": "me"
  }
}`
	claudeAfter = `{
  "mcpServers": {
    "existing": {
      "command": "node",
      "args": ["a.js"]
    }
  ,"my-server":{"args":["x","srv"],"command":"bun","env":{"K":"v"}}},
  "topLevel": {
    "keep": "me"
  }
}`

	opencodeBefore = `{
  "mcp": {
    "other": {
      "type": "remote",
      "url": "http://x"
    }
  },
  "a": 1
}`
	opencodeAfter = `{
  "mcp": {
    "other": {
      "type": "remote",
      "url": "http://x"
    }
  ,"my-server":{"command":["bun","x","srv"],"environment":{"K":"v"},"type":"local"}},
  "a": 1
}`

	codexBefore = `# top comment
[model]
provider = "openai"

[mcp_servers.other]
command = "node"
args = ["o.js"]
# inline comment kept

[mcp_servers.my-server]
command = "old"

[another]
x = 1
`
	codexAfter = `# top comment
[model]
provider = "openai"

[mcp_servers.other]
command = "node"
args = ["o.js"]
# inline comment kept

[mcp_servers.my-server]
command = "bun"
args = ["x", "srv"]
env = { "K" = "v" }

[another]
x = 1
`
)

// TestInstallMCPGolden exercises InstallMCP against a temp config file
// pre-populated with unrelated content, asserting the merged result matches
// byte-for-byte (the per-agent golden-file requirement).
func TestInstallMCPGolden(t *testing.T) {
	entry := model.MCPEntry{
		Name: "my-server", Command: "bun", Args: []string{"x", "srv"},
		Env: map[string]string{"K": "v"},
	}
	cases := []struct {
		id     ID
		rel    string
		before string
		want   string
	}{
		{ClaudeCode, ".claude.json", claudeBefore, claudeAfter},
		{Pi, filepath.Join(".config", "mcp", "mcp.json"), claudeBefore, claudeAfter},
		{OpenCode, filepath.Join(".config", "opencode", "opencode.json"), opencodeBefore, opencodeAfter},
		{Codex, filepath.Join(".codex", "config.toml"), codexBefore, codexAfter},
	}
	for _, tc := range cases {
		t.Run(string(tc.id), func(t *testing.T) {
			home := t.TempDir()
			path := filepath.Join(home, tc.rel)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.before), 0o644); err != nil {
				t.Fatal(err)
			}
			a := byID(t, tc.id)
			ins, err := a.InstallMCP(User(home), entry)
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("mismatch\n--- got ---\n%s\n--- want ---\n%s", got, tc.want)
			}
			if ins.Mechanism != MechanismConfig {
				t.Errorf("mechanism = %s, want config", ins.Mechanism)
			}
			if ins.Component != "my-server" || ins.ComponentType != model.ComponentMCP {
				t.Errorf("unexpected placement %+v", ins)
			}
		})
	}
}

// TestInstallMCPNewFile verifies a config file is created when absent.
func TestInstallMCPNewFile(t *testing.T) {
	a := byID(t, Codex)
	home := t.TempDir()
	ins, err := a.InstallMCP(User(home), model.MCPEntry{Name: "fresh", Command: "node", Args: []string{"s.js"}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".codex", "config.toml")
	if ins.Target != path {
		t.Fatalf("target = %s, want %s", ins.Target, path)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "[mcp_servers.fresh]\ncommand = \"node\"\nargs = [\"s.js\"]\n" {
		t.Fatalf("got %q", got)
	}
}

// TestInstallMCPRemoteOpenCode verifies remote entries map to the remote type.
func TestInstallMCPRemoteOpenCode(t *testing.T) {
	a := byID(t, OpenCode)
	home := t.TempDir()
	if _, err := a.InstallMCP(User(home), model.MCPEntry{Name: "api", Type: "remote", URL: "http://x/mcp"}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(home, ".config", "opencode", "opencode.json"))
	if string(got) != `{"mcp":{"api":{"type":"remote","url":"http://x/mcp"}}}` {
		t.Fatalf("got %q", got)
	}
}
