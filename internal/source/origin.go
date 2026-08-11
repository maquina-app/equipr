package source

import (
	"fmt"
	"regexp"
	"strings"
)

// Origin is a parsed `equipr add` argument, split into the part that is
// actually fetched and an optional subdirectory within the fetched tree that
// holds the plugin.
//
// The Agent Plugins spec defines a plugin as "a directory rooted at a single
// filesystem location" and leaves discovery and distribution to clients, so a
// repository holding several plugins has no spec-defined addressing. equipr
// addresses one by naming its directory in the origin — the repo itself stays
// a plain collection of independent, spec-clean packages with nothing
// equipr-specific in it.
type Origin struct {
	// Raw is the argument as the user typed it; it is what gets recorded as
	// Source.Origin and echoed back in messages.
	Raw string
	// Base is the part that is fetched: the clone URL, npm spec, or archive URL.
	Base string
	// Subpath is a clean relative directory within the fetched tree, or "" when
	// the plugin is at the root. Resolved from the explicit "#" form.
	Subpath string
	// TreeRest is the "<ref>/<path>" tail of a forge /tree/ or /blob/ URL. It
	// cannot be split without knowing the repository's real refs, so it stays
	// unresolved until after the fetch — see ResolveTree.
	TreeRest string
}

// treeURL matches a forge "browse" URL — the shape you get by copying a
// subdirectory out of the address bar on GitHub, GitLab, or Gitea.
var treeURL = regexp.MustCompile(`^(https?://[^/]+/[^/]+/[^/]+?)(?:\.git)?/(?:tree|blob)/(.+)$`)

// PlainOrigin is an origin fetched whole, with no subpath.
func PlainOrigin(raw string) Origin {
	return Origin{Raw: raw, Base: raw}
}

// ParseOrigin splits an add-origin into what to fetch and where the plugin sits
// inside it. Two forms name a subdirectory:
//
//	https://github.com/owner/repo#plugins/my-plugin        explicit, any host
//	https://github.com/owner/repo/tree/main/plugins/my-plugin   pasted from a browser
//
// The explicit "#" form is canonical: it is unambiguous and works for archive
// and npm origins too. The /tree/ form is a convenience whose "<ref>/<path>"
// tail is ambiguous on its own — a branch name may contain slashes — so it is
// resolved against the repository's real refs after fetching.
func ParseOrigin(raw string) (Origin, error) {
	o := Origin{Raw: strings.TrimSpace(raw)}

	if i := strings.LastIndex(o.Raw, "#"); i >= 0 {
		o.Base = strings.TrimSpace(o.Raw[:i])
		frag := strings.TrimSpace(o.Raw[i+1:])
		if o.Base == "" {
			return Origin{}, fmt.Errorf("origin %q has no source before the '#'", raw)
		}
		if frag == "" {
			return Origin{}, fmt.Errorf("origin %q ends in '#' with no subdirectory after it", raw)
		}
		sub, _ := normalizeSubdir(frag)
		if sub == "" {
			return Origin{}, fmt.Errorf("subdirectory %q in origin %q must be a relative path inside the source", frag, raw)
		}
		o.Subpath = sub
		return o, nil
	}

	if m := treeURL.FindStringSubmatch(o.Raw); m != nil {
		o.Base, o.TreeRest = m[1], m[2]
		return o, nil
	}

	o.Base = o.Raw
	return o, nil
}

// ResolveTree splits a pending TreeRest into a ref and a subdirectory, using the
// refs that actually exist in the fetched clone at dir rather than guessing
// where the branch name ends. It is a no-op for an origin with no TreeRest.
//
// equipr clones the default branch only, so a ref that resolves here is by
// construction the branch that was fetched; anything else is reported with the
// explicit "#" form as the way forward.
func (o *Origin) ResolveTree(dir string, refExists func(dir, ref string) bool, defaultBranch string) error {
	if o.TreeRest == "" {
		return nil
	}
	rest := o.TreeRest

	// Try the shortest ref first: "main" before "main/thing". A repository with
	// both a "main" branch and a "main/thing" branch is not resolvable from a
	// URL at all, and git itself would refuse the ambiguity.
	for i := 0; i <= len(rest); i++ {
		if i != len(rest) && rest[i] != '/' {
			continue
		}
		ref := rest[:i]
		if ref == "" || !refExists(dir, ref) {
			continue
		}
		sub := ""
		if i < len(rest) {
			sub, _ = normalizeSubdir(rest[i+1:])
			if sub == "" && strings.TrimSpace(rest[i+1:]) != "" {
				return fmt.Errorf("subdirectory %q in origin %q must be a relative path inside the source", rest[i+1:], o.Raw)
			}
		}
		o.TreeRest, o.Subpath = "", sub
		return nil
	}

	hint := o.Base + "#<subdirectory>"
	if branch := defaultBranch; branch != "" {
		return fmt.Errorf("cannot resolve %q in %s: equipr fetches the default branch (%s) only, "+
			"and no ref in that clone matches. For another branch, tag, or commit, fetch the repo and "+
			"name the directory explicitly: %s", rest, o.Base, branch, hint)
	}
	return fmt.Errorf("cannot resolve %q in %s: no matching ref in the clone. "+
		"Name the directory explicitly instead: %s", rest, o.Base, hint)
}

// ID derives the source ID. A subpath makes the plugin's own directory the
// identity, so two plugins added out of one repository do not collide on the
// repository name.
func (o Origin) ID() string {
	if o.Subpath != "" {
		return IDFromOrigin(o.Subpath)
	}
	if o.TreeRest != "" {
		return IDFromOrigin(o.TreeRest)
	}
	return IDFromOrigin(o.Base)
}
