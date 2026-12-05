package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/config"
	"github.com/maquina-app/equipr/internal/fetchr"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/source"
	"github.com/maquina-app/equipr/internal/state"
)

// ---------- local git fixture helpers ----------

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func commitAll(t *testing.T, dir, msg string) {
	t.Helper()
	git(t, dir, "add", "-A")
	git(t, dir, "-c", "user.email=t@e.dev", "-c", "user.name=t", "commit", "-qm", msg)
}

// apRepo builds an Agent-Plugins-format git repo with a skill named "demo" at
// the given plugin.json version + SKILL.md body.
func apRepo(t *testing.T, version, body string) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	writeAP(t, dir, version, body)
	commitAll(t, dir, "v"+version)
	return dir
}

func writeAP(t *testing.T, dir, version, body string) {
	t.Helper()
	mustWrite(t, filepath.Join(dir, "plugin.json"), `{"name":"demo","version":"`+version+`"}`)
	mustWrite(t, filepath.Join(dir, "skills", "demo", "SKILL.md"), body)
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newUpdateHarness clones repo into a cache dir, registers it as a source, and
// returns the cache path + the sources store + state store. home has all four
// agent config dirs present.
func newUpdateHarness(t *testing.T, repo string) (string, *config.SourcesStore, *state.Store, string) {
	t.Helper()
	cache := t.TempDir()
	if _, err := fetchr.GitClone(repo, cache); err != nil {
		t.Fatal(err)
	}
	sha, _ := fetchr.GitHeadSHA(cache)
	src, err := source.Load(cache, source.PlainOrigin(repo), "test", sha)
	if err != nil {
		t.Fatal(err)
	}
	if len(src.Plugins) != 1 || src.Plugins[0].Name != "demo" {
		t.Fatalf("unexpected plugin set: %+v", src.Plugins)
	}

	home := t.TempDir()
	for _, d := range []string{".claude", ".codex", ".config/opencode", ".pi/agent"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stateDir := filepath.Join(home, ".local", "state", "equipr")
	st := state.NewStore(filepath.Join(stateDir, "equipr.lock"), filepath.Join(stateDir, "installs.json"))
	sourcesStore := config.NewSourcesStore(filepath.Join(stateDir, "sources.json"))
	if err := sourcesStore.Save([]*model.Source{src}); err != nil {
		t.Fatal(err)
	}
	return cache, sourcesStore, st, home
}

// installDemoSkill installs the demo skill into every detected agent.
func installDemoSkill(t *testing.T, cache string, st *state.Store, home string) {
	t.Helper()
	sha, _ := fetchr.GitHeadSHA(cache)
	src, err := source.Load(cache, source.PlainOrigin(cache), "test", sha)
	if err != nil {
		t.Fatal(err)
	}
	agents, err := agent.DetectByIDs(home, agentIDsAll())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Run(Params{
		Home:       home,
		State:      st,
		Agents:     agents,
		Components: src.Plugins[0].Skills,
		SourceID:   "test",
		Plugin:     src.Plugins[0],
		SourceDir:  cache,
	}); err != nil {
		t.Fatal(err)
	}
}

func agentIDsAll() []agent.ID {
	return []agent.ID{agent.ClaudeCode, agent.Codex, agent.OpenCode, agent.Pi}
}

func readInstalled(t *testing.T, home string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(home, ".claude", "skills", "demo", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// ---------- tests ----------

// TestUpdateReappliesEverywhere covers the Phase 4 DoD: bumping a source's
// version re-applies to every recorded install location automatically.
func TestUpdateReappliesEverywhere(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	if got := readInstalled(t, home); got != "# demo\nv1\n" {
		t.Fatalf("initial install content = %q", got)
	}

	// bump the upstream source
	writeAP(t, repo, "2.0.0", "# demo\nv2\n")
	commitAll(t, repo, "v2")

	res, err := Update(UpdateParams{
		Home:    home,
		State:   st,
		Sources: sourcesStore,
		Policy:  ConflictOverwrite,
	})
	if err != nil {
		t.Fatal(err)
	}

	// every recorded agent was re-applied
	applied := map[string]bool{}
	for _, c := range res.Changes {
		if c.Kind == ChangeApplied {
			applied[c.Agent] = true
		}
	}
	for _, want := range []string{"claude-code", "codex", "opencode", "pi"} {
		if !applied[want] {
			t.Errorf("no ChangeApplied for agent %s", want)
		}
	}

	// installed file reflects the new content (copy agent)
	if got := readInstalled(t, home); got != "# demo\nv2\n" {
		t.Fatalf("after update installed content = %q, want v2", got)
	}
	// symlink agent resolves to the fresh source
	if b, err := os.ReadFile(filepath.Join(home, ".pi", "agent", "skills", "demo", "SKILL.md")); err != nil || string(b) != "# demo\nv2\n" {
		t.Fatalf("pi symlink content = %q (%v), want v2", b, err)
	}

	// sources.json got the new version
	srcs, _ := sourcesStore.Load()
	if len(srcs) != 1 || srcs[0].Plugins[0].Version != "2.0.0" {
		t.Fatalf("sources.json version not updated: %+v", srcs)
	}

	// records carry fresh hashes
	recs, _ := st.Load()
	for _, r := range recs {
		if r.Hash == "" {
			t.Fatalf("record %s hash not updated", r.ID)
		}
	}

	// a second update with no changes is a no-op (up-to-date)
	res2, err := Update(UpdateParams{Home: home, State: st, Sources: sourcesStore, Policy: ConflictOverwrite})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range res2.Changes {
		if c.Kind != ChangeUpToDate {
			t.Errorf("second update change %s/%s@%s = %s, want up-to-date", c.Plugin, c.Component, c.Agent, c.Kind)
		}
	}
}

// TestUpdateConflictPrompt verifies a locally-modified installed file triggers
// the conflict prompt instead of being silently overwritten (spec §10.3).
func TestUpdateConflictPrompt(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	// user locally edits the installed copy
	mustWrite(t, filepath.Join(home, ".claude", "skills", "demo", "SKILL.md"), "# demo\nMY LOCAL EDIT\n")

	writeAP(t, repo, "2.0.0", "# demo\nv2\n")
	commitAll(t, repo, "v2")

	// decline the overwrite → local edit preserved, record untouched
	prompted := false
	res, err := Update(UpdateParams{
		Home:    home,
		State:   st,
		Sources: sourcesStore,
		Policy:  ConflictPrompt,
		ConfirmConflict: func(rec *state.InstallRecord) (bool, error) {
			prompted = true
			return false, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !prompted {
		t.Fatal("conflict prompt was not invoked")
	}
	found := false
	for _, c := range res.Changes {
		if c.Agent == "claude-code" {
			if c.Kind != ChangeConflictSkipped {
				t.Fatalf("declined conflict change kind = %s, want conflict-skipped", c.Kind)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("no claude-code change reported")
	}
	if got := readInstalled(t, home); got != "# demo\nMY LOCAL EDIT\n" {
		t.Fatalf("local edit not preserved: %q", got)
	}

	// accept the overwrite → local edit replaced by fresh content
	res, err = Update(UpdateParams{
		Home:    home,
		State:   st,
		Sources: sourcesStore,
		Policy:  ConflictPrompt,
		ConfirmConflict: func(rec *state.InstallRecord) (bool, error) {
			return true, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	overwrote := false
	for _, c := range res.Changes {
		if c.Agent == "claude-code" && c.Kind == ChangeConflict {
			overwrote = true
		}
	}
	if !overwrote {
		t.Fatal("accepted conflict was not overwritten")
	}
	if got := readInstalled(t, home); got != "# demo\nv2\n" {
		t.Fatalf("accepted overwrite did not apply v2: %q", got)
	}
}

// TestUpdateConflictFail verifies --on-conflict=fail aborts the whole update.
func TestUpdateConflictFail(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	mustWrite(t, filepath.Join(home, ".claude", "skills", "demo", "SKILL.md"), "# demo\nMY LOCAL EDIT\n")
	writeAP(t, repo, "2.0.0", "# demo\nv2\n")
	commitAll(t, repo, "v2")

	_, err := Update(UpdateParams{Home: home, State: st, Sources: sourcesStore, Policy: ConflictFail})
	if err == nil {
		t.Fatal("expected error from --on-conflict=fail")
	}
}

// TestUpdateDryRun verifies --dry-run reports without touching anything: no
// prompt, no installed-file changes, no sources.json/installs.json writes.
func TestUpdateDryRun(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	writeAP(t, repo, "2.0.0", "# demo\nv2\n")
	commitAll(t, repo, "v2")

	prompted := false
	res, err := Update(UpdateParams{
		Home:    home,
		State:   st,
		Sources: sourcesStore,
		DryRun:  true,
		Policy:  ConflictPrompt,
		ConfirmConflict: func(rec *state.InstallRecord) (bool, error) {
			prompted = true
			return true, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if prompted {
		t.Fatal("dry-run must not prompt")
	}
	if len(res.Changes) == 0 {
		t.Fatal("dry-run reported no changes")
	}
	for _, c := range res.Changes {
		if c.Kind != ChangeDryRun {
			t.Errorf("dry-run change %s/%s@%s = %s, want would-update", c.Plugin, c.Component, c.Agent, c.Kind)
		}
	}

	// nothing installed changed
	if got := readInstalled(t, home); got != "# demo\nv1\n" {
		t.Fatalf("dry-run changed installed file: %q", got)
	}
	// sources.json unchanged (still v1.0.0)
	srcs, _ := sourcesStore.Load()
	if srcs[0].Plugins[0].Version != "1.0.0" {
		t.Fatalf("dry-run updated sources.json: %+v", srcs[0].Plugins[0])
	}
	// records unchanged
	recs, _ := st.Load()
	pre := recs[0].Hash
	for _, r := range recs {
		if r.Hash != pre {
			t.Fatal("dry-run changed record hash")
		}
	}
}

// TestStatus covers read-only status reporting: ok / modified / missing.
func TestStatus(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	entries, err := Status(st, sourcesStore)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.State != "ok" {
			t.Errorf("entry %s/%s@%s state = %s, want ok", e.Plugin, e.Component, e.Agent, e.State)
		}
	}

	// locally modify one agent's install
	mustWrite(t, filepath.Join(home, ".claude", "skills", "demo", "SKILL.md"), "# demo\nEDITED\n")
	entries, _ = Status(st, sourcesStore)
	for _, e := range entries {
		if e.Agent == "claude-code" && e.State != "modified" {
			t.Errorf("claude-code state = %s, want modified", e.State)
		}
	}

	// remove an install target entirely
	if err := os.RemoveAll(filepath.Join(home, ".pi", "agent", "skills", "demo")); err != nil {
		t.Fatal(err)
	}
	entries, _ = Status(st, sourcesStore)
	for _, e := range entries {
		if e.Agent == "pi" && e.State != "missing" {
			t.Errorf("pi state = %s, want missing", e.State)
		}
	}
}

// Regression: status checked targets with Lstat, so a symlinked install whose
// source dir vanished from the cache — a dangling link — reported "ok" while
// doctor flagged the same record broken-symlink.
func TestStatusDanglingSymlinkIsMissing(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	if err := os.RemoveAll(filepath.Join(cache, "skills", "demo")); err != nil {
		t.Fatal(err)
	}
	entries, err := Status(st, sourcesStore)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, e := range entries {
		if e.Mechanism != string(agent.MechanismSymlink) {
			continue
		}
		checked++
		if e.State != "missing" {
			t.Errorf("%s: dangling symlink state = %s, want missing", e.Agent, e.State)
		}
	}
	if checked == 0 {
		t.Fatal("no symlink records installed; the test is not exercising anything")
	}
	issues, err := Doctor(DoctorParams{Home: home, State: st, Sources: sourcesStore})
	if err != nil {
		t.Fatal(err)
	}
	broken := 0
	for _, is := range issues {
		if is.Kind == "broken-symlink" {
			broken++
		}
	}
	if broken != checked {
		t.Errorf("doctor broken-symlink findings = %d, want %d (one per dangling link)", broken, checked)
	}
}

// Regression: one source whose tree cannot be reloaded used to abort the
// whole update ("reload source %q after fetch"), blocking every other
// source's refresh. Update must hold the broken source's records unchanged —
// reported as refresh-failed, not acted on — and let the rest of the run
// proceed. The held source's digest is not persisted, so `doctor` keeps
// comparing its cache against the last good baseline.
func TestUpdateHoldsBrokenSource(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	// Make the cache tree unreloadable without network involvement: remove
	// .git (so no fetcher can pull) and the manifest (so Load cannot parse a
	// source from the tree).
	if err := os.RemoveAll(filepath.Join(cache, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(cache, "plugin.json")); err != nil {
		t.Fatal(err)
	}
	// Snapshot the registry before the run: the held source's row must be
	// untouched after, since refresh-failed sources are excluded from the
	// digest/version persist step.
	snapshot, err := sourcesStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	preDigest := snapshot[0].Digest

	res, err := Update(UpdateParams{
		Home:    home,
		State:   st,
		Sources: sourcesStore,
		Policy:  ConflictOverwrite,
	})
	if err != nil {
		t.Fatalf("update with one broken source aborted: %v", err)
	}
	if len(res.Changes) == 0 {
		t.Fatal("update reported no changes for a broken source")
	}
	for _, c := range res.Changes {
		if c.Kind != ChangeRefreshFailed {
			t.Errorf("change %s/%s@%s = %s, want refresh-failed", c.Plugin, c.Component, c.Agent, c.Kind)
		}
		if c.Err == "" {
			t.Errorf("refresh-failed change has no reason: %+v", c)
		}
	}

	// Records are held, not dropped; nothing was re-applied or lost.
	recs, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) == 0 {
		t.Fatal("records dropped for a held source")
	}
	if got := readInstalled(t, home); got != "# demo\nv1\n" {
		t.Fatalf("installed content changed while source was held: %q", got)
	}

	// sources.json row for the held source is untouched: refresh-failed
	// sources are excluded from the digest/version persist step, so the
	// `doctor` baseline stays the last good one.
	srcs, err := sourcesStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	if srcs[0].Digest != preDigest {
		t.Fatalf("held source's digest changed: %q -> %q", preDigest, srcs[0].Digest)
	}
}

// Regression: a component removed upstream used to drop its install record
// ("obsolete") while leaving the installed files on disk — and since
// uninstall is manifest-driven and the source stays registered (doctor's
// orphaned-record check never fires), no command could remove the files.
// The record is now KEPT until an explicit uninstall, and update keeps
// flagging it.
func TestUpdateObsoleteKeepsRecordUntilUninstall(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	// Remove the skill upstream and commit.
	if err := os.RemoveAll(filepath.Join(repo, "skills")); err != nil {
		t.Fatal(err)
	}
	commitAll(t, repo, "remove skill")

	res, err := Update(UpdateParams{
		Home:    home,
		State:   st,
		Sources: sourcesStore,
		Policy:  ConflictOverwrite,
	})
	if err != nil {
		t.Fatal(err)
	}
	obsolete := 0
	for _, c := range res.Changes {
		if c.Kind == ChangeObsolete {
			obsolete++
		}
	}
	if obsolete == 0 {
		t.Fatalf("no obsolete changes reported: %+v", res.Changes)
	}

	// The record survived and the installed file is still on disk.
	recs, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) == 0 {
		t.Fatal("record dropped for an obsolete component; uninstall can no longer find it")
	}
	target := filepath.Join(home, ".claude", "skills", "demo")
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("installed target vanished without uninstall: %v", err)
	}

	// uninstall is the exit from this state, and it removes both.
	if _, err := Uninstall(UninstallParams{Home: home, State: st, SourceID: "test", Plugin: "demo"}); err != nil {
		t.Fatalf("uninstall of an obsolete component: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("target still present after uninstall: %v", err)
	}
	recs, _ = st.Load()
	if len(recs) != 0 {
		t.Fatalf("records survive uninstall: %+v", recs)
	}
}

// Regression: under --dry-run, a locally-modified target was reported as a
// plain "would-update", indistinguishable from a normal pending update — the
// run's one decision-relevant warning (a local edit is about to be
// overwritten) was invisible in the preview. Dry-run conflicts are now
// marked (Change.Conflict, and "would-conflict" in the text report).
func TestUpdateDryRunMarksConflict(t *testing.T) {
	repo := apRepo(t, "1.0.0", "# demo\nv1\n")
	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)

	// Locally modify the installed copy so its hash diverges from the record.
	mustWrite(t, filepath.Join(home, ".claude", "skills", "demo", "SKILL.md"), "# demo\nEDITED\n")

	res, err := Update(UpdateParams{
		Home:    home,
		State:   st,
		Sources: sourcesStore,
		DryRun:  true, // no policy callback: prompt must not be needed
	})
	if err != nil {
		t.Fatal(err)
	}
	var marked *Change
	for i, c := range res.Changes {
		if c.Agent == "claude-code" {
			marked = &res.Changes[i]
		}
	}
	if marked == nil {
		t.Fatal("no dry-run change for the modified claude-code target")
	}
	if marked.Kind != ChangeDryRun {
		t.Fatalf("dry-run change kind = %s, want would-update", marked.Kind)
	}
	if !marked.Conflict {
		t.Fatal("dry-run change for the locally-modified target is not marked Conflict")
	}

	// The local edit is untouched and the prompt never ran.
	if got := readInstalled(t, home); got != "# demo\nEDITED\n" {
		t.Fatalf("dry-run clobbered the local edit: %q", got)
	}
}

// refreshedSourcesChanged compares plugins as name→version sets, not by list
// index: an upstream reorder must not rewrite sources.json (harmless churn
// that dates files and can race other writers), and a rename must not hide
// behind index alignment.
func TestRefreshedSourcesChangedComparesByName(t *testing.T) {
	reordered := func(ps []*model.Plugin) []*model.Plugin {
		return []*model.Plugin{ps[1], ps[0]}
	}
	cur := &model.Source{ID: "s", Digest: "d1", Plugins: []*model.Plugin{
		{Name: "a", Version: "1.0.0"}, {Name: "b", Version: "2.0.0"},
	}}
	fresh := &model.Source{ID: "s", Digest: "d1", Plugins: reordered(cur.Plugins)}

	if refreshedSourcesChanged([]*model.Source{cur}, map[string]*model.Source{"s": fresh}) {
		t.Fatal("an upstream plugin reorder was treated as a registry change")
	}

	// A rename is a real change, in either position.
	renamed := &model.Source{ID: "s", Digest: "d1", Plugins: []*model.Plugin{
		{Name: "c", Version: "2.0.0"}, {Name: "b", Version: "2.0.0"},
	}}
	if !refreshedSourcesChanged([]*model.Source{cur}, map[string]*model.Source{"s": renamed}) {
		t.Fatal("an upstream plugin rename hid behind index alignment")
	}

	// A new and a removed plugin are real changes too.
	added := &model.Source{ID: "s", Digest: "d1", Plugins: []*model.Plugin{
		{Name: "a", Version: "1.0.0"}, {Name: "b", Version: "2.0.0"}, {Name: "c", Version: "1.0.0"},
	}}
	if !refreshedSourcesChanged([]*model.Source{cur}, map[string]*model.Source{"s": added}) {
		t.Fatal("an added plugin was not detected")
	}
	dropped := &model.Source{ID: "s", Digest: "d1", Plugins: []*model.Plugin{
		{Name: "a", Version: "2.0.0"}, {Name: "c", Version: "1.0.0"},
	}}
	if !refreshedSourcesChanged([]*model.Source{cur}, map[string]*model.Source{"s": dropped}) {
		t.Fatal("a removed plugin was not detected")
	}
}

// Regression: when a refetch failed, update reloaded the unchanged cache with
// an empty SHA, so every plugin whose version comes from the git SHA (no
// version in plugin.json — the common case for a skills repo) resolved to
// "unknown", and that degraded version was persisted to sources.json and
// reported as the new version. One transient network failure rewrote the
// registry; the next good update then reported a spurious unknown→SHA change.
func TestUpdateFetchFailureKeepsSHAVersion(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q", "-b", "main")
	mustWrite(t, filepath.Join(repo, "plugin.json"), `{"name":"demo"}`)
	mustWrite(t, filepath.Join(repo, "skills", "demo", "SKILL.md"), "# demo\n")
	commitAll(t, repo, "init")

	cache, sourcesStore, st, home := newUpdateHarness(t, repo)
	installDemoSkill(t, cache, st, home)
	sha, err := fetchr.GitHeadSHA(cache)
	if err != nil {
		t.Fatal(err)
	}

	// The remote becomes unreachable: the pull fails, the cache is intact.
	if err := os.Rename(repo, repo+"-gone"); err != nil {
		t.Fatal(err)
	}
	res, err := Update(UpdateParams{Home: home, State: st, Sources: sourcesStore, Policy: ConflictSkip})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range res.Changes {
		if c.Err == "" {
			t.Errorf("change %+v does not report the failed fetch", c)
		}
		if c.NewVersion != sha {
			t.Errorf("new version = %q after a failed fetch, want the cached HEAD %q", c.NewVersion, sha)
		}
	}
	srcs, err := sourcesStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	if v := srcs[0].Plugins[0].Version; v != sha {
		t.Errorf("persisted version = %q after a failed fetch, want %q", v, sha)
	}
}
