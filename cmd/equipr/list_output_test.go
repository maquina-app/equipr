package main

import (
	"strings"
	"testing"

	"github.com/maquina-app/equipr/internal/model"
)

// listFixture registers one source holding two plugins: one with a mix of
// component types, one with none.
func listFixture(t *testing.T) {
	t.Helper()
	writeSource(t, "mkt", []*model.Plugin{
		{
			Name: "rich", Version: "2.0.0", SourceDir: ".",
			Skills:   []model.Component{{Type: model.ComponentSkill, Name: "seo-audit"}},
			Commands: []model.Component{{Type: model.ComponentCommand, Name: "plan"}, {Type: model.ComponentCommand, Name: "ship"}},
		},
		{Name: "empty", Version: "0.1.0", SourceDir: "."},
	}, "")
}

// `list` used to print "1 plugin(s)" per source and nothing else, so finding a
// skill meant three commands: list, list <source>, show <source>/<plugin>.
func TestListNestsPluginsWithCounts(t *testing.T) {
	fakeEnv(t)
	listFixture(t)

	out, err := execute(t, "list")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, want := range []string{"mkt", "rich", "2.0.0", "1 skill, 2 commands", "empty", "no components"} {
		if !strings.Contains(out, want) {
			t.Errorf("list output missing %q:\n%s", want, out)
		}
	}
	// Counts only — component names stay behind --components.
	if strings.Contains(out, "seo-audit") {
		t.Errorf("plain list should not expand component names:\n%s", out)
	}
	// No trailing whitespace: a padded final column left ragged line ends.
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if strings.TrimRight(line, " ") != line {
			t.Errorf("line has trailing whitespace: %q", line)
		}
	}
}

func TestListComponentsExpandsNames(t *testing.T) {
	fakeEnv(t)
	listFixture(t)

	for _, flag := range []string{"--components", "-c"} {
		out, err := execute(t, "list", flag)
		if err != nil {
			t.Fatalf("list %s: %v", flag, err)
		}
		for _, want := range []string{"skill", "seo-audit", "command", "plan", "ship"} {
			if !strings.Contains(out, want) {
				t.Errorf("list %s missing %q:\n%s", flag, want, out)
			}
		}
	}
}

// Typing a plugin at `list` is a natural guess; it used to read the whole
// argument as a source name and fail with `source "mkt/rich" not found`.
func TestListPluginArgDelegatesToShow(t *testing.T) {
	fakeEnv(t)
	listFixture(t)

	out, err := execute(t, "list", "mkt/rich")
	if err != nil {
		t.Fatalf("list mkt/rich: %v", err)
	}
	show, err := execute(t, "show", "mkt/rich")
	if err != nil {
		t.Fatalf("show mkt/rich: %v", err)
	}
	if out != show {
		t.Errorf("list <source>/<plugin> should print what show prints:\ngot:\n%s\nwant:\n%s", out, show)
	}

	// An unknown plugin under a real source still fails as not-found.
	if _, err := execute(t, "list", "mkt/nope"); exitCodeFor(err) != ExitNotFound {
		t.Errorf("list mkt/nope exit = %d, want %d", exitCodeFor(err), ExitNotFound)
	}
}
