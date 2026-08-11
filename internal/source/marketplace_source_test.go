package source

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMarketplaceObjectSourceIsSkipped verifies that a plugin entry whose
// "source" is an object form equipr cannot fetch (github/npm/archive) is
// skipped rather than failing the whole marketplace — one such entry used to
// abort parsing and take every usable sibling plugin with it.
func TestMarketplaceObjectSourceIsSkipped(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".claude-plugin"), 0o755)
	os.WriteFile(filepath.Join(dir, ".claude-plugin", "marketplace.json"), []byte(`{
	  "name": "mkt",
	  "plugins": [
	    {"name": "local-one", "source": "./plugins/local-one"},
	    {"name": "remote-one", "source": {"source": "github", "repo": "acme/remote"}},
	    {"name": "subdir-one", "source": {"source": "git-subdir", "path": "./plugins/subdir-one"}}
	  ]
	}`), 0o644)
	for _, name := range []string{"local-one", "subdir-one"} {
		skill := filepath.Join(dir, "plugins", name, "skills", name)
		os.MkdirAll(skill, 0o755)
		os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("# "+name), 0o644)
	}

	src, err := Load(dir, PlainOrigin(dir), "mkt", "")
	if err != nil {
		t.Fatalf("Load must not fail on an unfetchable source form: %v", err)
	}
	if len(src.Plugins) != 2 {
		t.Fatalf("got %d plugin(s), want the 2 in-tree ones", len(src.Plugins))
	}
	for _, p := range src.Plugins {
		if len(p.Skills) != 1 {
			t.Errorf("plugin %q resolved to %d skill(s), want 1", p.Name, len(p.Skills))
		}
	}
	if len(src.UnsupportedPlugins) != 1 || src.UnsupportedPlugins[0] != "remote-one" {
		t.Errorf("UnsupportedPlugins = %v, want [remote-one]", src.UnsupportedPlugins)
	}
}

// TestMarketplaceSourceCannotEscapeTree rejects a source path that would reach
// outside the fetched tree.
func TestMarketplaceSourceCannotEscapeTree(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".claude-plugin"), 0o755)
	os.WriteFile(filepath.Join(dir, ".claude-plugin", "marketplace.json"), []byte(`{
	  "name": "mkt",
	  "plugins": [{"name": "escape", "source": "../../../etc"}]
	}`), 0o644)

	src, err := Load(dir, PlainOrigin(dir), "mkt", "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(src.Plugins) != 0 {
		t.Errorf("a traversing source was resolved: %+v", src.Plugins)
	}
}

// A single-plugin marketplace roots its one entry at the repository itself
// ("./"). That normalizes to an empty subdir, which used to be indistinguishable
// from "equipr cannot resolve this source" — so the whole marketplace reported
// zero plugins and one skipped entry (github.com/coreyhaines31/marketingskills).
func TestMarketplaceRootSourceResolves(t *testing.T) {
	for _, form := range []string{`"./"`, `"."`, `{"source": "./"}`} {
		t.Run(form, func(t *testing.T) {
			dir := t.TempDir()
			os.MkdirAll(filepath.Join(dir, ".claude-plugin"), 0o755)
			os.WriteFile(filepath.Join(dir, ".claude-plugin", "marketplace.json"), []byte(`{
			  "name": "mkt",
			  "plugins": [{"name": "root-one", "version": "2.10.0", "source": `+form+`}]
			}`), 0o644)
			skill := filepath.Join(dir, "skills", "seo")
			os.MkdirAll(skill, 0o755)
			os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("# seo"), 0o644)

			src, err := Load(dir, PlainOrigin(dir), "mkt", "")
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if len(src.UnsupportedPlugins) != 0 {
				t.Errorf("UnsupportedPlugins = %v, want none", src.UnsupportedPlugins)
			}
			if len(src.Plugins) != 1 {
				t.Fatalf("got %d plugin(s), want 1", len(src.Plugins))
			}
			p := src.Plugins[0]
			if p.Name != "root-one" || p.Version != "2.10.0" {
				t.Errorf("plugin = %s %s, want root-one 2.10.0", p.Name, p.Version)
			}
			// SourceDir "." keeps install resolving LocalDir/SourceDir/Path.
			if p.SourceDir != "." {
				t.Errorf("SourceDir = %q, want \".\"", p.SourceDir)
			}
			if len(p.Skills) != 1 || p.Skills[0].Name != "seo" {
				t.Errorf("skills = %+v, want the root skills/seo", p.Skills)
			}
		})
	}
}
