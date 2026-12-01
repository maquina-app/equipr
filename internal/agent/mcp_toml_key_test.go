package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maquina-app/equipr/internal/model"
)

// TestCodexQuotesDottedServerName: MCP registries name servers reverse-DNS
// style, and an unquoted [mcp_servers.io.github.acme] declares nested tables
// rather than one server.
func TestCodexQuotesDottedServerName(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	a, _ := ByID(Codex)
	name := "io.github.acme/tools"

	if _, err := a.InstallMCP(User(home), model.MCPEntry{Name: name, Command: "node"}); err != nil {
		t.Fatalf("InstallMCP: %v", err)
	}
	path := filepath.Join(home, ".codex", "config.toml")
	raw, _ := os.ReadFile(path)
	want := `[mcp_servers."io.github.acme/tools"]`
	if !strings.Contains(string(raw), want) {
		t.Errorf("got:\n%s\nwant a quoted header %s", raw, want)
	}

	// Re-installing must replace the table, not append a duplicate (two tables
	// with the same key is invalid TOML).
	if _, err := a.InstallMCP(User(home), model.MCPEntry{Name: name, Command: "deno"}); err != nil {
		t.Fatalf("re-InstallMCP: %v", err)
	}
	raw, _ = os.ReadFile(path)
	if n := strings.Count(string(raw), want); n != 1 {
		t.Errorf("header appears %d times, want 1:\n%s", n, raw)
	}
	if strings.Contains(string(raw), `"node"`) {
		t.Errorf("stale table body survived re-install:\n%s", raw)
	}

	// And it must still be findable for removal.
	if err := a.RemoveMCP(User(home), name); err != nil {
		t.Fatalf("RemoveMCP: %v", err)
	}
	raw, _ = os.ReadFile(path)
	if strings.Contains(string(raw), "mcp_servers") {
		t.Errorf("server survived removal:\n%s", raw)
	}
}

// TestCodexMatchesHandWrittenQuotedHeader: a user may have written the table
// quoted where equipr would not. Matching on parsed key segments means we
// replace their table instead of appending a duplicate.
func TestCodexMatchesHandWrittenQuotedHeader(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	path := filepath.Join(home, ".codex", "config.toml")
	os.WriteFile(path, []byte("model = \"o3\"\n\n[mcp_servers.\"demo\"]\ncommand = \"old\"\n"), 0o644)

	a, _ := ByID(Codex)
	if _, err := a.InstallMCP(User(home), model.MCPEntry{Name: "demo", Command: "new"}); err != nil {
		t.Fatalf("InstallMCP: %v", err)
	}
	raw, _ := os.ReadFile(path)
	if n := strings.Count(string(raw), "mcp_servers"); n != 1 {
		t.Errorf("duplicate table created:\n%s", raw)
	}
	if !strings.Contains(string(raw), `command = "new"`) {
		t.Errorf("existing table was not updated:\n%s", raw)
	}
	if !strings.Contains(string(raw), `model = "o3"`) {
		t.Errorf("unrelated key was lost:\n%s", raw)
	}
}

// TestConfigWritePreservesMode: agent config files often hold credentials, so a
// merge must not loosen their permissions.
func TestConfigWritePreservesMode(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".claude.json")
	os.WriteFile(path, []byte(`{"other":1}`), 0o600)

	a, _ := ByID(ClaudeCode)
	if _, err := a.InstallMCP(User(home), model.MCPEntry{Name: "demo", Command: "node"}); err != nil {
		t.Fatalf("InstallMCP: %v", err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600 preserved", fi.Mode().Perm())
	}
}
