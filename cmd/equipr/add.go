package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/maquina-app/equipr/internal/errcode"
	"github.com/maquina-app/equipr/internal/fetchr"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/source"
	"github.com/maquina-app/equipr/internal/state"
	"github.com/spf13/cobra"
)

func newAddCmd() *cobra.Command {
	var ref string
	cmd := &cobra.Command{
		Use:   "add <origin>",
		Short: "Add a source (marketplace, Agent Plugins repo, npm package, or archive URL)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAdd(cmd, args[0], ref)
		},
	}
	cmd.Flags().StringVar(&ref, "ref", "",
		"pin a git source to a tag, branch, or commit sha (re-adding with another ref repins; without --ref, unpins)")
	cmd.Flags().Bool("json", false, "output as JSON for scripting")
	return cmd
}

func runAdd(cmd *cobra.Command, origin, ref string) error {
	a := newApp()
	if err := a.paths.Ensure(); err != nil {
		return err
	}

	// An origin may name a subdirectory of the fetched tree ("<url>#plugins/foo",
	// or a forge /tree/<ref>/<path> URL). Only the base is fetched; the subpath
	// selects which plugin inside it this source refers to.
	o, err := source.ParseOrigin(origin)
	if err != nil {
		return err
	}
	id := o.ID()
	// The ID is derived from the origin's final path segment, so two different
	// origins can derive the same one. Reject a collision before any fetch: a
	// fetch would git-pull the existing source's cache and register the new
	// origin against borrowed content. (The authoritative check runs again
	// under the equipr lock after the fetch.) A --ref repin keeps the origin,
	// so it is never a collision.
	//
	// Whether the ID is already registered also decides cleanup below: a
	// failed add removes only a cache dir it brought into being, never the
	// cache of a registered source being refreshed. If the registry cannot be
	// read, assume registered — keeping a dir is recoverable, deleting one is
	// not.
	registered := true
	if list, err := a.allSources(); err == nil {
		if coll := collidingSource(list, id, o.Raw); coll != nil {
			return sourceIDConflict(id, coll)
		}
		registered = findSourceOrNil(list, id) != nil
	}
	sourcesDir := filepath.Join(a.paths.CacheDir, "sources")
	dest := filepath.Join(sourcesDir, id)

	// Classify the origin (git / npm / archive) and fetch it (spec §8). Re-add
	// of an existing source refreshes: git pulls, npm/archive re-fetch.
	kind := source.DetectOrigin(o.Base)
	// Catch a local path no fetcher can use before shelling out, so the failure
	// names the real problem instead of arriving as a git clone error.
	if err := source.CheckLocalOrigin(o.Base, kind); err != nil {
		return err
	}
	if ref != "" {
		if kind != model.OriginGit {
			return fmt.Errorf("--ref applies to git sources only; %s is fetched via %s", o.Base, kind)
		}
		if o.TreeRest != "" {
			return fmt.Errorf("--ref cannot be combined with a /tree/ URL, which already names a ref; "+
				"use %s#<subdirectory> --ref %s", o.Base, ref)
		}
	}

	// Fetching writes into this source's cache entries, which concurrent
	// installs may be reading: take the cache lock exclusively. It is released
	// before the global lock is taken below (never wait on the global lock
	// while holding a cache lock).
	unlockCache, err := state.LockCache(a.paths.CacheDir, id, false)
	if err != nil {
		return err
	}
	var sha string
	if ref != "" {
		// A pinned tree is fetched into its own entry, keyed by commit, so the
		// unpinned tree — and anything installed from it — is left as it was.
		cmd.PrintErrf("Fetching %s at %s\n", o.Base, ref)
		sha, dest, err = fetchr.FetchPinned(sourcesDir, id, o.Base, ref)
	} else {
		cmd.PrintErrf("Fetching %s\n", o.Base)
		sha, err = fetchr.Fetch(kind, o.Base, dest)
	}
	if err != nil {
		unlockCache()
		return err
	}

	// A /tree/<ref>/<path> URL cannot be split without knowing the repo's real
	// refs, so it is resolved now that the clone exists. A tree fetched for a
	// new ID that turns out unusable is poison for the next add of that ID
	// (Fetch would git-pull it), so it is removed on the way out. A registered
	// source's cache is never removed here: re-add is its refresh path,
	// symlinked installs (opencode, pi) point into it, and an upstream that
	// broke its manifest must not take the user's installed skills with it.
	discard := func() {
		if !registered {
			os.RemoveAll(dest)
		}
	}
	if err := o.ResolveTree(dest, fetchr.GitRefExists, fetchr.GitDefaultBranch(dest)); err != nil {
		discard() // under the cache lock, before releasing it
		unlockCache()
		return err
	}

	src, err := source.Load(dest, o, id, sha)
	if err != nil {
		discard() // under the cache lock, before releasing it
		unlockCache()
		return err
	}
	if ref != "" {
		src.Ref, src.ResolvedSHA = ref, sha
	}
	src.Digest = source.TreeDigest(source.EffectiveRoot(dest, o.Subpath))
	src.AddedAt = time.Now()
	unlockCache()

	// sources.json is shared with update/remove, which mutate it under the
	// equipr lock; take the same lock here so a concurrent run cannot clobber
	// the registry.
	lock, err := a.installs.Lock()
	if err != nil {
		return err
	}
	defer lock.Unlock()

	list, err := a.allSources()
	if err != nil {
		return err
	}
	// The authoritative collision check: concurrent runs could have changed
	// the registry since the pre-fetch check. Refusing here must not touch
	// the existing source's cache dir (this is not a failed-add cleanup).
	if coll := collidingSource(list, src.ID, src.Origin); coll != nil {
		return sourceIDConflict(src.ID, coll)
	}
	if prev := findSourceOrNil(list, src.ID); prev != nil && prev.Ref != src.Ref {
		switch {
		case src.Ref == "":
			cmd.PrintErrf("Unpinned %s (was pinned to %s); it now tracks the default branch\n", src.ID, prev.Ref)
		case prev.Ref == "":
			cmd.PrintErrf("Pinned %s to %s\n", src.ID, src.Ref)
		default:
			cmd.PrintErrf("Repinned %s from %s to %s\n", src.ID, prev.Ref, src.Ref)
		}
	}
	list = upsertSource(list, src)
	if err := a.sources.Save(list); err != nil {
		return err
	}

	if jsonFlag(cmd) {
		return writeJSON(cmd, map[string]any{"source": summarizeSource(src)})
	}
	outf(cmd, "Added %s (%s, fetched via %s) with %d plugin(s)\n", src.ID, src.Type, src.Kind, len(src.Plugins))
	if src.Ref != "" {
		outf(cmd, "  pinned to %s (%s)\n", src.Ref, src.ResolvedSHA)
	}
	for _, p := range src.Plugins {
		outf(cmd, "  - %s %s\n", p.Name, p.Version)
	}
	if n := len(src.UnsupportedPlugins); n > 0 {
		cmd.PrintErrf("Skipped %d plugin(s) whose source form equipr cannot fetch: %s\n",
			n, strings.Join(src.UnsupportedPlugins, ", "))
	}
	return nil
}

// collidingSource returns the registered source claiming the ID for a
// DIFFERENT origin, or nil. Re-adding the same origin is the intended refresh
// path and must stay allowed.
func collidingSource(list []*model.Source, id, origin string) *model.Source {
	norm := strings.TrimRight(origin, "/")
	for _, s := range list {
		if s.ID == id && strings.TrimRight(s.Origin, "/") != norm {
			return s
		}
	}
	return nil
}

// sourceIDConflict refuses to re-use a registered source ID for a different
// origin. It maps to exit 3, the documented conflict code.
func sourceIDConflict(id string, coll *model.Source) error {
	return fmt.Errorf("%w: source id %q already belongs to origin %q; equipr derives the id from "+
		"the origin's final path segment, so remove the existing source first or add an origin "+
		"that names this plugin more specifically",
		errcode.ErrConflict, id, coll.Origin)
}

// upsertSource replaces an existing source with the same ID, or appends.
// Re-adding a source is a refresh, not a new registration, so the original
// AddedAt is carried forward rather than reset to now.
func upsertSource(list []*model.Source, add *model.Source) []*model.Source {
	for i, s := range list {
		if s.ID == add.ID {
			if !s.AddedAt.IsZero() {
				add.AddedAt = s.AddedAt
			}
			list[i] = add
			return list
		}
	}
	return append(list, add)
}

func findSourceOrNil(list []*model.Source, id string) *model.Source {
	for _, s := range list {
		if s.ID == id {
			return s
		}
	}
	return nil
}
