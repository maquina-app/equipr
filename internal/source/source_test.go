package source

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/maquina-app/equipr/internal/model"
)

// writeFile creates a file (and parent dirs) under t.TempDir-ish root.
func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// marketplaceFixture builds a Claude Code marketplace tree.
func marketplaceFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, root, ".claude-plugin/marketplace.json", `{
  "name": "test-market",
  "plugins": [
    { "name": "alpha", "source": "./alpha", "version": "1.0.0" },
    { "name": "beta",  "source": "./beta",  "version": "2.0.0" }
  ]
}`)
	writeFile(t, root, "alpha/.claude-plugin/plugin.json", `{
  "name": "alpha", "version": "1.2.0",
  "description": "Alpha plugin", "repository": "https://example.com/alpha"
}`)
	writeFile(t, root, "alpha/skills/alpha-skill/SKILL.md", "# alpha-skill\n")
	writeFile(t, root, "alpha/commands/deploy.md", "# deploy\n")
	writeFile(t, root, "beta/.claude-plugin/plugin.json", `{
  "name": "beta", "version": "2.0.0"
}`)
	return root
}

// apFixture builds an Agent Plugins v1 package tree.
func apFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, root, "plugin.json", `{
  "$schema": "https://agent-plugins.org/v1",
  "name": "solo",
  "version": "0.9.0",
  "description": "Single AP plugin",
  "author": { "name": "Jane", "email": "j@e.dev" }
}`)
	writeFile(t, root, "skills/one/SKILL.md", "# one\n")
	writeFile(t, root, "skills/two/SKILL.md", "# two\n")
	writeFile(t, root, "mcp.json", `{
  "mcpServers": { "alpha": { "command": "npx", "args": ["alpha-server"] } }
}`)
	return root
}

func TestDetect(t *testing.T) {
	mp := marketplaceFixture(t)
	if typ, err := Detect(mp); err != nil || typ != model.SourceTypeMarketplace {
		t.Fatalf("marketplace detect = %v, %v", typ, err)
	}
	ap := apFixture(t)
	if typ, err := Detect(ap); err != nil || typ != model.SourceTypePlugin {
		t.Fatalf("ap detect = %v, %v", typ, err)
	}
	empty := t.TempDir()
	if _, err := Detect(empty); err == nil {
		t.Fatal("expected error detecting unknown source")
	}
}

func TestLoadMarketplace(t *testing.T) {
	src, err := Load(marketplaceFixture(t), PlainOrigin("https://example.com/test-market"), "test-market", "sha123")
	if err != nil {
		t.Fatal(err)
	}
	if src.Type != model.SourceTypeMarketplace {
		t.Fatalf("type = %v", src.Type)
	}
	if len(src.Plugins) != 2 {
		t.Fatalf("plugins = %d, want 2", len(src.Plugins))
	}
	alpha := src.Plugins[0]
	if alpha.Name != "alpha" || alpha.Version != "1.2.0" {
		t.Errorf("alpha = %s %s; want alpha 1.2.0 (plugin.json wins cascade)", alpha.Name, alpha.Version)
	}
	if alpha.SourceDir != "alpha" {
		t.Errorf("alpha SourceDir = %q", alpha.SourceDir)
	}
	if len(alpha.Skills) != 1 || alpha.Skills[0].Name != "alpha-skill" {
		t.Errorf("alpha skills = %+v", alpha.Skills)
	}
	if len(alpha.Commands) != 1 || alpha.Commands[0].Name != "deploy" {
		t.Errorf("alpha commands = %+v", alpha.Commands)
	}
	beta := src.Plugins[1]
	if beta.Version != "2.0.0" {
		t.Errorf("beta version = %s, want 2.0.0", beta.Version)
	}
}

func TestLoadAPPlugin(t *testing.T) {
	src, err := Load(apFixture(t), PlainOrigin("/tmp/solo"), "solo", "sha456")
	if err != nil {
		t.Fatal(err)
	}
	if src.Type != model.SourceTypePlugin {
		t.Fatalf("type = %v", src.Type)
	}
	if len(src.Plugins) != 1 {
		t.Fatalf("plugins = %d, want 1", len(src.Plugins))
	}
	p := src.Plugins[0]
	if p.Name != "solo" || p.Version != "0.9.0" {
		t.Errorf("plugin = %s %s", p.Name, p.Version)
	}
	if p.SourceDir != "." {
		t.Errorf("SourceDir = %q, want .", p.SourceDir)
	}
	if len(p.Skills) != 2 {
		t.Errorf("skills = %d, want 2", len(p.Skills))
	}
	if len(p.MCPServers) != 1 || p.MCPServers[0].Name != "alpha" {
		t.Errorf("mcp = %+v", p.MCPServers)
	}
}

func TestIDFromOrigin(t *testing.T) {
	cases := map[string]string{
		"https://github.com/maquina-app/rails-claude-code":     "rails-claude-code",
		"git@github.com:maquina-app/rails-claude-code.git":     "rails-claude-code",
		"https://github.com/maquina-app/rails-claude-code.git": "rails-claude-code",
		"/tmp/ap-fixture":                      "ap-fixture",
		"https://example.com/pkg-1.0.0.zip":    "pkg-1.0.0",
		"https://example.com/pkg-1.0.0.tar.gz": "pkg-1.0.0",
	}
	for origin, want := range cases {
		if got := IDFromOrigin(origin); got != want {
			t.Errorf("IDFromOrigin(%q) = %q, want %q", origin, got, want)
		}
	}
}

func TestDetectOrigin(t *testing.T) {
	// an existing dir/path is treated as git.
	localDir := apFixture(t)
	cases := map[string]model.OriginKind{
		"https://github.com/a/b":          model.OriginGit,
		"git@github.com:a/b.git":          model.OriginGit,
		"https://github.com/a/b.git":      model.OriginGit,
		localDir:                          model.OriginGit,
		"npm:some-pkg":                    model.OriginNPM,
		"npm:@scope/pkg@1.2.3":            model.OriginNPM,
		"some-pkg":                        model.OriginNPM,
		"some-pkg@1.2.3":                  model.OriginNPM,
		"@scope/pkg":                      model.OriginNPM,
		"https://example.com/plug.zip":    model.OriginArchive,
		"https://example.com/plug.tar.gz": model.OriginArchive,
		"https://example.com/plug.tgz":    model.OriginArchive,
	}
	for origin, want := range cases {
		if got := DetectOrigin(origin); got != want {
			t.Errorf("DetectOrigin(%q) = %q, want %q", origin, got, want)
		}
	}
}

func TestLoadSetsKind(t *testing.T) {
	dir := apFixture(t)
	for origin, want := range map[string]model.OriginKind{
		dir:                   model.OriginGit,
		"some-pkg":            model.OriginNPM,
		"https://e.com/p.zip": model.OriginArchive,
	} {
		src, err := Load(dir, PlainOrigin(origin), "id", "")
		if err != nil {
			t.Fatalf("Load(%q): %v", origin, err)
		}
		if src.Kind != want {
			t.Errorf("Load kind for %q = %q, want %q", origin, src.Kind, want)
		}
	}
}

func TestTreeDigest(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "plugin.json", `{"name":"demo","version":"1.0.0"}`)
	writeFile(t, dir, "skills/demo/SKILL.md", "# demo\n")

	d1 := TreeDigest(dir)
	if d1 == "" {
		t.Fatal("TreeDigest returned empty")
	}

	// Same content → same digest.
	if d2 := TreeDigest(dir); d2 != d1 {
		t.Errorf("digest not stable: %s != %s", d1, d2)
	}

	// A change in content changes the digest.
	writeFile(t, dir, "skills/demo/SKILL.md", "# demo\nchanged\n")
	d3 := TreeDigest(dir)
	if d3 == d1 {
		t.Errorf("digest did not change after content edit")
	}

	// A .git dir must not affect the digest (compare against d3, the state just
	// before .git was added).
	writeFile(t, dir, ".git/objects/abc", "x")
	if d4 := TreeDigest(dir); d4 != d3 {
		t.Errorf("digest should ignore .git, got %s != %s", d4, d3)
	}

	// Missing dir → empty.
	if got := TreeDigest(filepath.Join(dir, "nope")); got != "" {
		t.Errorf("missing dir digest = %q, want empty", got)
	}
}
