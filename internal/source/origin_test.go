package source

import (
	"strings"
	"testing"
)

func TestParseOriginExplicitSubpath(t *testing.T) {
	cases := []struct{ raw, base, sub string }{
		{"https://github.com/o/r#plugins/foo", "https://github.com/o/r", "plugins/foo"},
		{"https://github.com/o/r#./plugins/foo", "https://github.com/o/r", "plugins/foo"},
		{"https://github.com/o/r.git#foo", "https://github.com/o/r.git", "foo"},
		{"git@github.com:o/r.git#plugins/foo", "git@github.com:o/r.git", "plugins/foo"},
		{"https://example.com/p.zip#plugins/foo", "https://example.com/p.zip", "plugins/foo"},
		{"/local/repo#plugins/foo", "/local/repo", "plugins/foo"},
	}
	for _, c := range cases {
		o, err := ParseOrigin(c.raw)
		if err != nil {
			t.Fatalf("ParseOrigin(%q): %v", c.raw, err)
		}
		if o.Base != c.base || o.Subpath != c.sub {
			t.Errorf("ParseOrigin(%q) = base %q sub %q; want %q / %q", c.raw, o.Base, o.Subpath, c.base, c.sub)
		}
		if o.Raw != c.raw {
			t.Errorf("Raw = %q, want %q (the origin is recorded as typed)", o.Raw, c.raw)
		}
	}
}

// A subpath must not change how the origin is fetched: an archive with a
// fragment is still an archive. Classifying the raw string would see no .zip
// suffix and fall through to git.
func TestParseOriginKindClassifiesBaseNotRaw(t *testing.T) {
	o, err := ParseOrigin("https://example.com/pkg.zip#plugins/foo")
	if err != nil {
		t.Fatal(err)
	}
	if got := DetectOrigin(o.Base); got != "archive" {
		t.Errorf("DetectOrigin(base) = %q, want archive", got)
	}
	if got := DetectOrigin(o.Raw); got == "archive" {
		t.Fatal("raw origin classified as archive; the test no longer proves base-vs-raw matters")
	}
}

func TestParseOriginTreeURL(t *testing.T) {
	for _, raw := range []string{
		"https://github.com/o/r/tree/main/plugins/foo",
		"https://github.com/o/r/blob/main/plugins/foo",
		"https://gitlab.com/o/r/tree/main/plugins/foo",
		"https://github.com/o/r.git/tree/main/plugins/foo",
	} {
		o, err := ParseOrigin(raw)
		if err != nil {
			t.Fatalf("ParseOrigin(%q): %v", raw, err)
		}
		if o.Base != strings.TrimSuffix(strings.Split(raw, "/tree/")[0], ".git") &&
			o.Base != strings.TrimSuffix(strings.Split(raw, "/blob/")[0], ".git") {
			t.Errorf("Base = %q for %q", o.Base, raw)
		}
		if o.TreeRest != "main/plugins/foo" {
			t.Errorf("TreeRest = %q, want main/plugins/foo", o.TreeRest)
		}
		if o.Subpath != "" {
			t.Errorf("Subpath = %q; a /tree/ URL must stay unresolved until after the fetch", o.Subpath)
		}
	}
}

func TestParseOriginPlain(t *testing.T) {
	o, err := ParseOrigin("https://github.com/o/r")
	if err != nil {
		t.Fatal(err)
	}
	if o.Subpath != "" || o.TreeRest != "" || o.Base != "https://github.com/o/r" {
		t.Errorf("plain origin parsed as %+v", o)
	}
}

func TestParseOriginRejectsEscapingSubpath(t *testing.T) {
	for _, raw := range []string{
		"https://github.com/o/r#../../etc",
		"https://github.com/o/r#/etc/passwd",
		"https://github.com/o/r#..",
		"https://github.com/o/r#.",
		"https://github.com/o/r#",
		"#plugins/foo",
	} {
		if o, err := ParseOrigin(raw); err == nil {
			t.Errorf("ParseOrigin(%q) = %+v, want error", raw, o)
		}
	}
}

// refs fakes a clone's ref table so ResolveTree can be exercised without git.
func refs(names ...string) func(string, string) bool {
	set := map[string]bool{}
	for _, n := range names {
		set[n] = true
	}
	return func(_, ref string) bool { return set[ref] }
}

func TestResolveTreeSplitsAtRealRef(t *testing.T) {
	cases := []struct {
		rest, ref, wantSub string
		known              []string
	}{
		{rest: "main/plugins/foo", wantSub: "plugins/foo", known: []string{"main"}},
		{rest: "main/foo", wantSub: "foo", known: []string{"main"}},
		// A branch name containing a slash is why this cannot be split by
		// counting segments.
		{rest: "feature/x/plugins/foo", wantSub: "plugins/foo", known: []string{"feature/x"}},
		// Whole tail is the ref: the plugin is at the repo root.
		{rest: "main", wantSub: "", known: []string{"main"}},
	}
	for _, c := range cases {
		o := Origin{Raw: "https://github.com/o/r/tree/" + c.rest, Base: "https://github.com/o/r", TreeRest: c.rest}
		if err := o.ResolveTree("/clone", refs(c.known...), "main"); err != nil {
			t.Fatalf("ResolveTree(%q): %v", c.rest, err)
		}
		if o.Subpath != c.wantSub {
			t.Errorf("ResolveTree(%q) subpath = %q, want %q", c.rest, o.Subpath, c.wantSub)
		}
		if o.TreeRest != "" {
			t.Errorf("TreeRest not cleared after resolve: %q", o.TreeRest)
		}
	}
}

// equipr clones the default branch only. A URL naming any other ref must fail
// loudly and point at the explicit form, never silently install the default
// branch's copy of that path.
func TestResolveTreeUnknownRefIsAnActionableError(t *testing.T) {
	o := Origin{Raw: "https://github.com/o/r/tree/v2.0/plugins/foo", Base: "https://github.com/o/r", TreeRest: "v2.0/plugins/foo"}
	err := o.ResolveTree("/clone", refs("main"), "main")
	if err == nil {
		t.Fatal("ResolveTree resolved a ref that does not exist in the clone")
	}
	for _, want := range []string{"default branch", "main", "#"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
	if o.Subpath != "" {
		t.Errorf("Subpath = %q after a failed resolve; must stay empty", o.Subpath)
	}
}

func TestResolveTreeNoopWithoutTreeRest(t *testing.T) {
	o := Origin{Raw: "https://github.com/o/r#plugins/foo", Base: "https://github.com/o/r", Subpath: "plugins/foo"}
	if err := o.ResolveTree("/clone", refs(), ""); err != nil {
		t.Fatalf("ResolveTree on an already-resolved origin: %v", err)
	}
	if o.Subpath != "plugins/foo" {
		t.Errorf("Subpath = %q, want it untouched", o.Subpath)
	}
}

// Two plugins added out of one repository must not collide on the repo name —
// the cache dir is keyed by source ID.
func TestIDDistinguishesPluginsOfOneRepo(t *testing.T) {
	a, _ := ParseOrigin("https://github.com/mariochavez/skills#plugins/claude-md-auditor")
	b, _ := ParseOrigin("https://github.com/mariochavez/skills#plugins/recuerd0-memory-graph")
	if a.ID() == b.ID() {
		t.Fatalf("both plugins got ID %q; they would share one cache dir", a.ID())
	}
	if a.ID() != "claude-md-auditor" || b.ID() != "recuerd0-memory-graph" {
		t.Errorf("IDs = %q / %q, want the plugin directory names", a.ID(), b.ID())
	}
	// The ID is needed before the fetch, so the /tree/ form must also key off
	// the trailing directory rather than the repo.
	c, _ := ParseOrigin("https://github.com/mariochavez/skills/tree/main/plugins/claude-md-auditor")
	if c.ID() != "claude-md-auditor" {
		t.Errorf("tree-form ID = %q, want claude-md-auditor", c.ID())
	}
	if p, _ := ParseOrigin("https://github.com/mariochavez/skills"); p.ID() != "skills" {
		t.Errorf("plain ID = %q, want skills", p.ID())
	}
}
