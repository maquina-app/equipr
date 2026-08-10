package source

import (
	"path/filepath"
	"testing"
)

// multiPluginFixture is the shape this feature exists for: one tree holding
// several independent Agent Plugins packages, each rooted at its own
// plugin.json, with no index file tying them together — because the AP spec
// defines none.
func multiPluginFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"alpha", "beta"} {
		writeFile(t, root, filepath.Join("plugins", name, "plugin.json"), `{
  "$schema": "https://agent-plugins.org/schemas/1.0.0/plugin.schema.json",
  "name": "`+name+`",
  "version": "1.0.0",
  "description": "plugin `+name+`"
}`)
		writeFile(t, root, filepath.Join("plugins", name, "skills", name, "SKILL.md"),
			"---\nname: "+name+"\ndescription: d\n---\n# "+name+"\n")
	}
	return root
}

func TestLoadSubpathSelectsOnePluginOfMany(t *testing.T) {
	root := multiPluginFixture(t)

	// The tree root itself is not a plugin — no manifest, no marketplace. This
	// is exactly the failure a subpath origin is meant to route around.
	if _, err := Load(root, PlainOrigin(root), "whole", ""); err == nil {
		t.Fatal("Load on a multi-plugin tree root succeeded; it has no manifest of its own")
	}

	for _, name := range []string{"alpha", "beta"} {
		o := Origin{Raw: root + "#plugins/" + name, Base: root, Subpath: "plugins/" + name}
		src, err := Load(root, o, name, "")
		if err != nil {
			t.Fatalf("Load(%s): %v", name, err)
		}
		if src.Type != "plugin" {
			t.Errorf("Type = %q, want plugin", src.Type)
		}
		if src.LocalDir != root {
			t.Errorf("LocalDir = %q, want the fetched tree root %q", src.LocalDir, root)
		}
		if src.Subpath != "plugins/"+name {
			t.Errorf("Subpath = %q, want plugins/%s", src.Subpath, name)
		}
		if len(src.Plugins) != 1 || src.Plugins[0].Name != name {
			t.Fatalf("plugins = %+v, want exactly %q", src.Plugins, name)
		}
		p := src.Plugins[0]
		// Install resolves LocalDir/SourceDir/Component.Path, so SourceDir must
		// stay anchored at LocalDir even though the plugin lives further down.
		if p.SourceDir != "plugins/"+name {
			t.Errorf("SourceDir = %q, want plugins/%s", p.SourceDir, name)
		}
		if len(p.Skills) != 1 || p.Skills[0].Name != name {
			t.Fatalf("skills = %+v, want one skill %q", p.Skills, name)
		}
		got := filepath.Join(src.LocalDir, p.SourceDir, p.Skills[0].Path, "SKILL.md")
		if !fileExists(got) {
			t.Errorf("resolved skill path %q does not exist", got)
		}
	}
}

// A plugin at the tree root keeps SourceDir "." — the pre-subpath behavior must
// be untouched for every source already in users' state files.
func TestLoadWithoutSubpathIsUnchanged(t *testing.T) {
	src, err := Load(apFixture(t), PlainOrigin("/tmp/solo"), "solo", "sha")
	if err != nil {
		t.Fatal(err)
	}
	if src.Subpath != "" {
		t.Errorf("Subpath = %q, want empty", src.Subpath)
	}
	if got := src.Plugins[0].SourceDir; got != "." {
		t.Errorf("SourceDir = %q, want \".\"", got)
	}
}

// A marketplace reached through a subpath must compose both halves: the
// marketplace entry's own "./dir" is relative to the marketplace, which is
// itself relative to the fetched tree.
func TestLoadSubpathComposesWithMarketplaceEntries(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "vendor/mkt/.claude-plugin/marketplace.json",
		`{"name":"m","plugins":[{"name":"one","source":"./plugins/one","version":"1.0.0"}]}`)
	writeFile(t, root, "vendor/mkt/plugins/one/skills/one/SKILL.md",
		"---\nname: one\ndescription: d\n---\n# one\n")

	o := Origin{Raw: root + "#vendor/mkt", Base: root, Subpath: "vendor/mkt"}
	src, err := Load(root, o, "mkt", "")
	if err != nil {
		t.Fatal(err)
	}
	if src.Type != "marketplace" {
		t.Fatalf("Type = %q, want marketplace", src.Type)
	}
	want := filepath.Join("vendor", "mkt", "plugins", "one")
	if got := src.Plugins[0].SourceDir; got != want {
		t.Fatalf("SourceDir = %q, want %q", got, want)
	}
	if !fileExists(filepath.Join(src.LocalDir, src.Plugins[0].SourceDir, "skills", "one", "SKILL.md")) {
		t.Error("composed SourceDir does not resolve to the plugin's content")
	}
}
