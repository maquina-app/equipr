package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/maquina-app/equipr/internal/model"
)

// TestRemoveMCPGolden removes a merged server and asserts only that server's
// bytes are gone; unrelated content (other servers, other keys) is preserved.
func TestRemoveMCPGolden(t *testing.T) {
	cases := []struct {
		id     ID
		rel    string
		before string
		after  string
	}{
		{
			ClaudeCode, ".claude.json",
			`{
  "mcpServers": {
    "existing": {
      "command": "node",
      "args": ["a.js"]
    }
  },
  "topLevel": {
    "keep": "me"
  }
}`,
			`{
  "mcpServers": {
    "existing": {
      "command": "node",
      "args": ["a.js"]
    }
  },
  "topLevel": {
    "keep": "me"
  }
}`,
		},
		{
			OpenCode, filepath.Join(".config", "opencode", "opencode.json"),
			`{
  "mcp": {
    "other": {
      "type": "remote",
      "url": "http://x"
    }
  },
  "a": 1
}`,
			`{
  "mcp": {
    "other": {
      "type": "remote",
      "url": "http://x"
    }
  },
  "a": 1
}`,
		},
		{
			Codex, filepath.Join(".codex", "config.toml"),
			`# top comment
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
`,
			`# top comment
[model]
provider = "openai"

[mcp_servers.other]
command = "node"
args = ["o.js"]
# inline comment kept

[another]
x = 1
`,
		},
	}
	for _, tc := range cases {
		t.Run(string(tc.id), func(t *testing.T) {
			home := t.TempDir()
			path := filepath.Join(home, tc.rel)
			a := byID(t, tc.id)

			// start from unrelated content
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.before), 0o644); err != nil {
				t.Fatal(err)
			}

			// install my-server on top of the unrelated content
			if _, err := a.InstallMCP(User(home), model.MCPEntry{Name: "my-server", Command: "bun", Args: []string{"x", "srv"}}); err != nil {
				t.Fatal(err)
			}
			// then remove it
			if err := a.RemoveMCP(User(home), "my-server"); err != nil {
				t.Fatal(err)
			}

			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.after {
				t.Fatalf("mismatch\n--- got ---\n%s\n--- want ---\n%s", got, tc.after)
			}
		})
	}
}

// TestRemoveMCPAbsentIsNoop verifies removing a server that was never merged
// leaves the file untouched, and that a missing config file is a no-op.
func TestRemoveMCPAbsentIsNoop(t *testing.T) {
	a := byID(t, Codex)
	home := t.TempDir()

	// no config file at all -> no-op, no error
	if err := a.RemoveMCP(User(home), "ghost"); err != nil {
		t.Fatalf("missing file should be a no-op, got %v", err)
	}

	// config exists but server absent -> unchanged
	path := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[model]\nprovider = \"openai\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.RemoveMCP(User(home), "ghost"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "[model]\nprovider = \"openai\"\n" {
		t.Fatalf("got %q", got)
	}
}
