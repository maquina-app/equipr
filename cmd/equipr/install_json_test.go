package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

type installJSON struct {
	Scope      string            `json:"scope"`
	Root       *string           `json:"root"`
	Installed  []map[string]any  `json:"installed"`
	Skipped    []map[string]any  `json:"skipped"`
	GitExclude *gitExcludeReport `json:"git_exclude"`
}

var entryKeys = []string{"source", "plugin", "component", "kind", "agent", "target", "mechanism",
	"plugin_version", "ref", "resolved_sha", "content_hash", "result"}

func TestInstallJSONProjectSchema(t *testing.T) {
	fakeEnv(t)
	repo, v1 := pinFixture(t)
	if out, err := executeOut(t, "add", repo, "--ref", "v1"); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	main, wt := gitProject(t, map[string]string{})
	out, err := executeOut(t, "install", "golden-plugin/golden", "--scope", "project", "--root", wt,
		"-a", "claude-code", "-a", "codex", "--yes", "--on-conflict", "skip", "--json")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	var rep installJSON
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if rep.Scope != "project" || rep.Root == nil || *rep.Root != wt {
		t.Errorf("scope/root: %s %v", rep.Scope, rep.Root)
	}
	if rep.GitExclude == nil || rep.GitExclude.File != filepath.Join(main, ".git", "info", "exclude") || rep.GitExclude.Lines != 4 {
		t.Errorf("git_exclude: %+v", rep.GitExclude)
	}
	if len(rep.Installed) != 3 || len(rep.Skipped) != 3 {
		t.Fatalf("installed %d skipped %d\n%s", len(rep.Installed), len(rep.Skipped), out)
	}
	for _, e := range rep.Installed {
		for _, k := range entryKeys {
			if _, ok := e[k]; !ok {
				t.Errorf("entry missing %q: %v", k, e)
			}
		}
		wantMech := "copy"
		if e["kind"] == "mcp" {
			wantMech = "config"
		}
		if e["result"] != "installed" || e["mechanism"] != wantMech || e["ref"] != "v1" || e["resolved_sha"] != v1 ||
			e["plugin_version"] != "1.0.0" || !strings.HasPrefix(e["content_hash"].(string), "t1:") {
			t.Errorf("entry: %v", e)
		}
		if tgt := e["target"].(string); filepath.IsAbs(tgt) || !strings.HasPrefix(tgt, ".") {
			t.Errorf("target not root-relative: %s", tgt)
		}
	}
	for _, e := range rep.Skipped {
		if e["agent"] != "codex" || e["result"] != "skipped" ||
			!strings.Contains(e["reason"].(string), "no verified project-scope location") {
			t.Errorf("skipped entry: %v", e)
		}
	}

	// Re-running reports every placement unchanged.
	out, _ = executeOut(t, "install", "golden-plugin/golden", "--scope", "project", "--root", wt,
		"-a", "claude-code", "--yes", "--json")
	json.Unmarshal([]byte(out), &rep)
	for _, e := range rep.Installed {
		if e["result"] != "unchanged" {
			t.Errorf("re-install %s: %v", e["component"], e["result"])
		}
	}
}

func TestInstallJSONUserSchema(t *testing.T) {
	home := fakeEnv(t)
	repo := goldenFixture(t)
	if out, err := executeOut(t, "add", repo); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	out, err := executeOut(t, "install", "golden-plugin/golden:demo", "-a", "claude-code", "--yes", "--json")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	if strings.Contains(out, `"root"`) || strings.Contains(out, `"git_exclude"`) {
		t.Errorf("user scope should omit root and git_exclude:\n%s", out)
	}
	var rep installJSON
	json.Unmarshal([]byte(out), &rep)
	if rep.Scope != "user" || len(rep.Installed) != 1 ||
		rep.Installed[0]["target"] != filepath.Join(home, ".claude", "skills", "demo") {
		t.Errorf("user report: %+v", rep)
	}
}
