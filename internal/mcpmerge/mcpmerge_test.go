package mcpmerge

import (
	"strings"
	"testing"
)

// golden cases assert byte-for-byte preservation of unrelated content. The
// expected "after" strings were produced by the editor itself and are frozen
// here so any regression in surgical behavior fails the test.
func TestSetJSONAddsKeyPreservingOthers(t *testing.T) {
	before := `{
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
	value := `{"args":["x","srv"],"command":"bun","env":{"K":"v"}}`
	got, err := SetJSON([]byte(before), "mcpServers."+EscapeJSONPath("my-server"), []byte(value))
	if err != nil {
		t.Fatal(err)
	}
	want := `{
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
	if string(got) != want {
		t.Fatalf("mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestSetJSONNewFile(t *testing.T) {
	value := `{"command":"bun","args":["x","srv"]}`
	got, err := SetJSON(nil, "mcpServers."+EscapeJSONPath("my-server"), []byte(value))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"mcpServers":{"my-server":{"command":"bun","args":["x","srv"]}}}` {
		t.Fatalf("got %s", got)
	}
}

func TestSetJSONEscapesDottedName(t *testing.T) {
	before := `{"mcpServers":{"a.b":{"command":"old"}},"x":1}`
	got, err := SetJSON([]byte(before), "mcpServers."+EscapeJSONPath("a.b"), []byte(`{"command":"new"}`))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"mcpServers":{"a.b":{"command":"new"}},"x":1}` {
		t.Fatalf("got %s", got)
	}
}

func TestSetTOMLTableReplacePreservesOthers(t *testing.T) {
	before := `# top comment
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
	got, err := SetTOMLTable([]byte(before), "[mcp_servers.my-server]",
		"command = \"new\"\nargs = [\"a\", \"b\"]\nenv = { \"K\" = \"v\" }")
	if err != nil {
		t.Fatal(err)
	}
	want := `# top comment
[model]
provider = "openai"

[mcp_servers.other]
command = "node"
args = ["o.js"]
# inline comment kept

[mcp_servers.my-server]
command = "new"
args = ["a", "b"]
env = { "K" = "v" }

[another]
x = 1
`
	if string(got) != want {
		t.Fatalf("mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestSetTOMLTableAppends(t *testing.T) {
	before := `[model]
provider = "openai"
`
	got, err := SetTOMLTable([]byte(before), "[mcp_servers.fresh]", "command = \"fresh\"")
	if err != nil {
		t.Fatal(err)
	}
	want := `[model]
provider = "openai"

[mcp_servers.fresh]
command = "fresh"
`
	if string(got) != want {
		t.Fatalf("mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestSetTOMLTableEmptyFile(t *testing.T) {
	got, err := SetTOMLTable(nil, "[mcp_servers.fresh]", "command = \"fresh\"")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "[mcp_servers.fresh]\ncommand = \"fresh\"\n" {
		t.Fatalf("got %q", got)
	}
}

func TestTomlQuote(t *testing.T) {
	cases := map[string]string{
		`simple`:   `"simple"`,
		`has "q"`:  `"has \"q\""`,
		`a\b`:      `"a\\b"`,
		"tab\tend": `"tab\tend"`,
	}
	for in, want := range cases {
		if got := TomlQuote(in); got != want {
			t.Errorf("TomlQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestEscapeJSONPath(t *testing.T) {
	if got, want := EscapeJSONPath("a.b:c"), `a\.b\:c`; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if got, want := EscapeJSONPath("plain-name"), `plain-name`; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestCRLFPreserved(t *testing.T) {
	before := "[model]\r\nprovider = \"openai\"\r\n"
	got, err := SetTOMLTable([]byte(before), "[mcp_servers.x]", "command = \"c\"")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "[model]\r\n") {
		t.Fatalf("CRLF in untouched lines lost: %q", got)
	}
}

// DeleteJSON removes only the named key, preserving every other byte.
func TestDeleteJSONPreservesOthers(t *testing.T) {
	before := `{
  "mcpServers": {
    "existing": {"command": "node"},
    "gone": {"command": "bun"}
  },
  "topLevel": {"keep": "me"}
}`
	got, err := DeleteJSON([]byte(before), "mcpServers."+EscapeJSONPath("gone"))
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "mcpServers": {
    "existing": {"command": "node"}
  },
  "topLevel": {"keep": "me"}
}`
	if string(got) != want {
		t.Fatalf("mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// Deleting a path that is not present must leave the document unchanged.
func TestDeleteJSONMissingIsNoop(t *testing.T) {
	before := `{"mcpServers":{"a":{}},"x":1}`
	got, err := DeleteJSON([]byte(before), "mcpServers."+EscapeJSONPath("nope"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != before {
		t.Fatalf("got %s", got)
	}
}

func TestDeleteJSONEscapedName(t *testing.T) {
	before := `{"mcpServers":{"a.b":{"command":"x"}},"keep":true}`
	got, err := DeleteJSON([]byte(before), "mcpServers."+EscapeJSONPath("a.b"))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"mcpServers":{},"keep":true}` // empty parent object is left in place (valid)
	if string(got) != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

// DeleteTOMLTable removes a middle table and its blank separator, leaving the
// surrounding tables byte-for-byte intact.
func TestDeleteTOMLTableMiddle(t *testing.T) {
	before := `# top comment
[model]
provider = "openai"

[mcp_servers.other]
command = "node"
args = ["o.js"]
# keep me

[mcp_servers.gone]
command = "bun"

[mcp_servers.stay]
command = "keep"

[another]
x = 1
`
	got, err := DeleteTOMLTable([]byte(before), "[mcp_servers.gone]")
	if err != nil {
		t.Fatal(err)
	}
	want := `# top comment
[model]
provider = "openai"

[mcp_servers.other]
command = "node"
args = ["o.js"]
# keep me

[mcp_servers.stay]
command = "keep"

[another]
x = 1
`
	if string(got) != want {
		t.Fatalf("mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// Deleting the last table must preserve everything before it, including the
// trailing newline.
func TestDeleteTOMLTableAtEnd(t *testing.T) {
	before := `[model]
provider = "openai"

[mcp_servers.gone]
command = "bun"
`
	got, err := DeleteTOMLTable([]byte(before), "[mcp_servers.gone]")
	if err != nil {
		t.Fatal(err)
	}
	want := `[model]
provider = "openai"
`
	if string(got) != want {
		t.Fatalf("mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// Deleting a table that is the whole document yields an empty file.
func TestDeleteTOMLTableOnlyTable(t *testing.T) {
	before := "[mcp_servers.gone]\ncommand = \"bun\"\n"
	got, err := DeleteTOMLTable([]byte(before), "[mcp_servers.gone]")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("got %q, want empty", got)
	}
}

func TestDeleteTOMLTableAbsentIsNoop(t *testing.T) {
	before := "[model]\nprovider = \"openai\"\n"
	got, err := DeleteTOMLTable([]byte(before), "[mcp_servers.nope]")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != before {
		t.Fatalf("got %q", got)
	}
}

func TestHasJSON(t *testing.T) {
	doc := []byte(`{"mcpServers":{"a.b":{"command":"x"}},"projects":{"/p":{"mcpServers":{"c":{}}}},"url":"https://c.example"}`)
	cases := []struct {
		path string
		want bool
	}{
		{"mcpServers." + EscapeJSONPath("a.b"), true},
		{"mcpServers." + EscapeJSONPath("a"), false},
		{"mcpServers." + EscapeJSONPath("c"), false}, // only nested under projects
	}
	for _, c := range cases {
		if got := HasJSON(doc, c.path); got != c.want {
			t.Errorf("HasJSON(%q) = %v, want %v", c.path, got, c.want)
		}
	}
	if HasJSON([]byte(`{not json`), "mcpServers.a") {
		t.Error("HasJSON on invalid JSON should be false")
	}
	if HasJSON(nil, "mcpServers.a") {
		t.Error("HasJSON on an empty document should be false")
	}
}

func TestHasTOMLTable(t *testing.T) {
	doc := []byte("# demo = 1\n[mcp_servers.\"io.github.acme\"]\ncommand = \"x\"\n\n[other]\nkey = \"demo\"\n")
	if !HasTOMLTable(doc, "[mcp_servers."+TomlKey("io.github.acme")+"]") {
		t.Error("quoted dotted server table not found")
	}
	if HasTOMLTable(doc, "[mcp_servers."+TomlKey("demo")+"]") {
		t.Error("a name in a comment or value must not count as a table")
	}
	if HasTOMLTable(doc, "[mcp_servers."+TomlKey("io")+"]") {
		t.Error("a prefix segment of a quoted key must not count")
	}
}
