package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maquina-app/equipr/internal/model"
)

// A plugin that really ships nothing installable must say so before any
// prompt runs — the check used to sit after agent detection and the component
// picker, so this reported "no agents detected" instead.
func TestInstallEmptyPluginFailsBeforePrompting(t *testing.T) {
	fakeEnvWithAgents(t, false)
	writeSource(t, "demo", []*model.Plugin{{Name: "demo", Version: "1.0.0", SourceDir: "."}}, "")

	_, err := execute(t, "install", "demo/demo")
	if err == nil {
		t.Fatal("install of a component-less plugin should fail")
	}
	if !strings.Contains(err.Error(), "no installable") {
		t.Errorf("error = %v, want the 'no installable components' message", err)
	}
}

// `add` stamps AddedAt; re-adding the same source is a refresh and must keep
// the original registration time rather than resetting it (it used to be left
// at the zero time, serializing as 0001-01-01).
func TestAddStampsAndPreservesAddedAt(t *testing.T) {
	fakeEnv(t)
	fixture := makeGitFixture(t)

	if _, err := execute(t, "add", fixture); err != nil {
		t.Fatalf("add: %v", err)
	}
	first := loadOneSource(t)
	if first.AddedAt.IsZero() {
		t.Fatalf("AddedAt not stamped on add: %v", first.AddedAt)
	}
	if time.Since(first.AddedAt) > time.Minute {
		t.Errorf("AddedAt = %v, want roughly now", first.AddedAt)
	}

	if _, err := execute(t, "add", fixture); err != nil {
		t.Fatalf("re-add: %v", err)
	}
	if got := loadOneSource(t).AddedAt; !got.Equal(first.AddedAt) {
		t.Errorf("re-add changed AddedAt: %v, want %v", got, first.AddedAt)
	}
}

func loadOneSource(t *testing.T) *model.Source {
	t.Helper()
	list := readSources(t)
	if len(list) != 1 {
		t.Fatalf("got %d sources, want 1", len(list))
	}
	return list[0]
}

// `update` replaces the registry entry with a freshly parsed source, which
// carries no registration time. AddedAt must be carried across that swap.
func TestUpdatePreservesAddedAt(t *testing.T) {
	fakeEnv(t)
	fixture := makeGitFixture(t)

	if _, err := execute(t, "add", fixture); err != nil {
		t.Fatalf("add: %v", err)
	}
	added := loadOneSource(t)
	if added.AddedAt.IsZero() {
		t.Fatal("AddedAt not stamped on add")
	}
	if _, err := execute(t, "install", added.ID+"/demo", "--yes", "-a", "claude-code"); err != nil {
		t.Fatalf("install: %v", err)
	}

	// Change the upstream content so update actually rewrites sources.json.
	if err := os.WriteFile(filepath.Join(fixture, "skills", "demo", "SKILL.md"),
		[]byte("# demo\nv2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, fixture, "add", "-A")
	runGit(t, fixture, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", "v2")

	if out, err := execute(t, "update"); err != nil {
		t.Fatalf("update: %v\n%s", err, out)
	}
	if got := loadOneSource(t).AddedAt; !got.Equal(added.AddedAt) {
		t.Errorf("update changed AddedAt: %v, want %v", got, added.AddedAt)
	}
}
