// Package install orchestrates installing components into target agents,
// writing install records under the equipr state lock.
package install

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/maquina-app/equipr/internal/agent"
	"github.com/maquina-app/equipr/internal/errcode"
	"github.com/maquina-app/equipr/internal/model"
	"github.com/maquina-app/equipr/internal/state"
)

// Params describes one install run.
type Params struct {
	Home string
	// Scope is where components land. Unset means the user scope rooted at
	// Home, which is the 0.4.0 behavior.
	Scope      agent.Scope
	State      *state.Store
	Agents     []*agent.Agent    // target agents, already detected + selected
	Components []model.Component // components to install
	SourceID   string
	Plugin     *model.Plugin
	SourceDir  string // local dir of the plugin's content
	// ResolvedSHA is the commit of a pinned source, stamped on every record.
	ResolvedSHA string
	// CacheDir, when set, makes the run hold a shared lock on SourceID's cache
	// entries while it copies from them, so a concurrent fetch cannot change
	// the tree mid-copy. Empty (tests) disables cache locking.
	CacheDir string

	// Policy is how a locally-modified (or pre-existing) target is handled
	// (spec §10.3 --on-conflict). It mirrors update's ConflictPolicy. When empty
	// it defaults to ConflictPrompt.
	Policy ConflictPolicy
	// ConfirmConflict decides whether to overwrite a conflicting target under
	// ConflictPrompt. It returns true to overwrite. When nil and Policy is
	// prompt, conflicts resolve to skip (safe default for non-interactive use).
	ConfirmConflict func(rec *state.InstallRecord) (bool, error)
	// Guard, when set, is asked about every planned placement before anything
	// is written. A non-nil error refuses that placement: under ConflictSkip it
	// becomes a skipped outcome, otherwise the whole run fails with it. Project
	// scope uses it to refuse merging into a git-tracked .mcp.json.
	Guard func(a *agent.Agent, c model.Component, target string) error
}

// OutcomeKind is what happened to one planned placement.
type OutcomeKind string

const (
	// OutcomeInstalled means the target did not exist and was created.
	OutcomeInstalled OutcomeKind = "installed"
	// OutcomeUnchanged means the target was ours and already held this content.
	OutcomeUnchanged OutcomeKind = "unchanged"
	// OutcomeOverwritten means an existing target was replaced.
	OutcomeOverwritten OutcomeKind = "overwritten"
	// OutcomeSkipped means nothing was written for this placement.
	OutcomeSkipped OutcomeKind = "skipped"
)

// Outcome reports one agent × component placement.
type Outcome struct {
	Agent     agent.ID
	Component model.Component
	Result    OutcomeKind
	// Target is the absolute path the component was (or would have been)
	// placed at; empty when the agent has no location for it in this scope.
	Target string
	// Record is the install record written for this placement, or the prior
	// record kept in place for a skipped one (nil when there was none).
	Record *state.InstallRecord
	// Reason explains a skipped outcome.
	Reason string
}

// Result reports what this run installed. Records holds only the placements
// made by this invocation — not the whole manifest. Outcomes holds one entry
// per planned placement, skipped ones included, in plan order.
type Result struct {
	Records  []*state.InstallRecord
	Outcomes []Outcome
	// All is the whole manifest as saved for this scope (absolute paths). The
	// caller needs it to rebuild state derived from every install in a project
	// root, such as its git exclude block.
	All []*state.InstallRecord
}

// placement is one planned agent × component install.
type placement struct {
	agent  *agent.Agent
	comp   model.Component
	target string
	prior  *state.InstallRecord
}

// Run installs each component into each agent, then persists install records.
// The lock is held for the whole operation. Before overwriting a target that is
// locally modified (or was not installed by us), the --on-conflict policy is
// applied instead of silently overwriting. MCP components are excluded from the
// conflict check (a targeted single-key merge only touches the key we own).
//
// Every placement is planned before anything is written, so a component the
// scope cannot take (an agent with no project layout, a refused guard) fails
// the run before it has half-installed a plugin.
func Run(p Params) (*Result, error) {
	scope := resolveScope(p.Home, p.Scope)
	lock, err := p.State.Lock()
	if err != nil {
		return nil, err
	}
	defer lock.Unlock()

	// Lock order: the manifest lock first, then the cache lock.
	unlockCache, err := state.LockCache(p.CacheDir, p.SourceID, true)
	if err != nil {
		return nil, err
	}
	defer unlockCache()

	existing, err := loadRecords(p.State, scope)
	if err != nil {
		return nil, err
	}
	// Prior records for this source/plugin give us the last hash we recorded,
	// so re-installs can tell a target we own (unchanged) from a local edit.
	priorByKey := map[string]*state.InstallRecord{}
	for _, r := range existing {
		if r.SourceID == p.SourceID && r.Plugin == p.Plugin.Name {
			priorByKey[recordKey(r)] = r
		}
	}

	res := &Result{}
	var plan []placement
	for _, a := range p.Agents {
		ag := a
		if scope.IsProject() {
			// Project installs always copy: a symlink would point out of the
			// worktree into the user's cache, and break when it is refreshed.
			c := *a
			c.Mechanism = agent.MechanismCopy
			ag = &c
		}
		for _, c := range p.Components {
			pl := placement{agent: ag, comp: c, prior: priorByKey[componentKey(ag.ID, c)]}
			target, err := ag.TargetPath(scope, c)
			if err == nil && p.Guard != nil {
				err = p.Guard(ag, c, target)
			}
			if err != nil {
				if p.Policy != ConflictSkip {
					return nil, err
				}
				res.Outcomes = append(res.Outcomes, Outcome{
					Agent: ag.ID, Component: c, Result: OutcomeSkipped,
					Target: target, Record: pl.prior, Reason: err.Error(),
				})
				continue
			}
			pl.target = target
			plan = append(plan, pl)
		}
	}

	// Start from records not owned by this source/plugin so we don't duplicate
	// on re-install. Records of placements we skip are carried over below.
	kept := filterOut(existing, p.SourceID, p.Plugin.Name)
	planned := map[string]bool{}
	for _, pl := range plan {
		planned[componentKey(pl.agent.ID, pl.comp)] = true
	}
	for _, o := range res.Outcomes {
		if o.Record != nil {
			kept = append(kept, o.Record)
		}
	}
	// Records of this plugin that this run neither plans nor skipped (another
	// agent or component than the ones requested) are kept as they are.
	for key, r := range priorByKey {
		if !planned[key] && !skippedKey(res.Outcomes, key) {
			kept = append(kept, r)
		}
	}

	var skippedRecs []*state.InstallRecord
	for _, pl := range plan {
		a, c := pl.agent, pl.comp
		// Conflict check: skip MCP (targeted single-key merge is idempotent).
		if c.Type != model.ComponentMCP && conflictAtInstall(pl.prior, pl.target) {
			overwrite, err := resolveInstallConflict(p, pl.prior,
				fmt.Sprintf("%s/%s (%s) - %s", p.Plugin.Name, c.Name, a.ID, pl.target))
			if err != nil {
				return nil, err
			}
			if !overwrite {
				// user declined / policy skip: leave target alone, keep its record
				if pl.prior != nil {
					skippedRecs = append(skippedRecs, pl.prior)
				}
				res.Outcomes = append(res.Outcomes, Outcome{
					Agent: a.ID, Component: c, Result: OutcomeSkipped, Target: pl.target,
					Record: pl.prior, Reason: "target was modified locally or not installed by equipr",
				})
				continue
			}
		}

		existed := pathExists(pl.target)
		var before []byte
		if c.Type == model.ComponentMCP {
			before, _ = os.ReadFile(pl.target)
		}

		var ins *agent.Installed
		switch c.Type {
		case model.ComponentSkill:
			ins, err = a.InstallSkill(scope, p.SourceDir, c)
		case model.ComponentCommand:
			ins, err = a.InstallCommand(scope, p.SourceDir, c)
		case model.ComponentMCP:
			entry, ok := mcpByName(p.Plugin.MCPServers, c.Name)
			if !ok {
				return nil, fmt.Errorf("%w: MCP server %q in plugin %q", errcode.ErrNotFound, c.Name, p.Plugin.Name)
			}
			ins, err = a.InstallMCP(scope, entry)
		default:
			continue
		}
		if err != nil {
			return nil, err
		}

		rec := &state.InstallRecord{
			ID:            recordID(p.SourceID, p.Plugin.Name, ins),
			SourceID:      p.SourceID,
			Plugin:        p.Plugin.Name,
			Component:     ins.Component,
			ComponentType: ins.ComponentType,
			Agent:         string(ins.AgentID),
			Mechanism:     string(ins.Mechanism),
			Target:        ins.Target,
			SourcePath:    ins.SourcePath,
			Hash:          hashOf(ins.SourcePath),
			ResolvedSHA:   p.ResolvedSHA,
			InstalledAt:   timeNow(),
		}
		res.Records = append(res.Records, rec)

		result := OutcomeInstalled
		switch {
		case c.Type == model.ComponentMCP:
			after, _ := os.ReadFile(pl.target)
			if existed && bytes.Equal(before, after) {
				result = OutcomeUnchanged
			} else if pl.prior != nil {
				result = OutcomeOverwritten
			}
		case pl.prior != nil && pl.prior.Hash == rec.Hash && pl.prior.Target == rec.Target && existed:
			// It was ours, held this exact content, and was not modified (a
			// modified target either went through the conflict policy above or
			// would not have matched).
			result = OutcomeUnchanged
		case existed:
			result = OutcomeOverwritten
		}
		res.Outcomes = append(res.Outcomes, Outcome{
			Agent: a.ID, Component: c, Result: result, Target: pl.target, Record: rec,
		})
	}

	kept = append(kept, res.Records...)
	kept = append(kept, skippedRecs...)

	if err := saveRecords(p.State, scope, kept); err != nil {
		return nil, err
	}
	res.All = kept
	return res, nil
}

func skippedKey(outs []Outcome, key string) bool {
	for _, o := range outs {
		if o.Result == OutcomeSkipped && componentKey(o.Agent, o.Component) == key {
			return true
		}
	}
	return false
}

// conflictAtInstall reports whether installing into target would clobber a
// locally-modified (or foreign) target. With a prior record we use the same
// mechanism-aware check as update; without one, any existing target we'd
// overwrite counts as a conflict.
func conflictAtInstall(prior *state.InstallRecord, target string) bool {
	if prior != nil {
		return localModified(prior)
	}
	return pathExists(target)
}

// resolveInstallConflict applies the --on-conflict policy to a pre-install
// conflict, returning whether to overwrite.
func resolveInstallConflict(p Params, rec *state.InstallRecord, label string) (bool, error) {
	return resolvePolicy(p.Policy, func() (bool, error) {
		if p.ConfirmConflict == nil {
			return false, nil
		}
		return p.ConfirmConflict(rec)
	}, label)
}

// resolvePolicy is the shared --on-conflict resolver used by install and update.
func resolvePolicy(policy ConflictPolicy, confirm func() (bool, error), label string) (bool, error) {
	switch policy {
	case ConflictOverwrite:
		return true, nil
	case ConflictSkip:
		return false, nil
	case ConflictFail:
		return false, fmt.Errorf("%w: %s (use --on-conflict=overwrite|skip)", errcode.ErrConflict, label)
	case ConflictPrompt, "":
		if confirm == nil {
			return false, nil
		}
		return confirm()
	default:
		return false, fmt.Errorf("unknown --on-conflict policy %q", policy)
	}
}

func recordKey(r *state.InstallRecord) string {
	return r.Agent + "|" + string(r.ComponentType) + "|" + r.Component
}

func componentKey(aid agent.ID, c model.Component) string {
	return string(aid) + "|" + string(c.Type) + "|" + c.Name
}

// filterOut returns records whose (source, plugin) do not match.
func filterOut(recs []*state.InstallRecord, sourceID, plugin string) []*state.InstallRecord {
	var out []*state.InstallRecord
	for _, r := range recs {
		if r.SourceID == sourceID && r.Plugin == plugin {
			continue
		}
		out = append(out, r)
	}
	return out
}

// mcpByName finds an MCPEntry by name in a plugin's server list.
func mcpByName(servers []model.MCPEntry, name string) (model.MCPEntry, bool) {
	for _, s := range servers {
		if s.Name == name {
			return s, true
		}
	}
	return model.MCPEntry{}, false
}

// timeNow is a variable so tests can override it.
var timeNow = time.Now

func recordID(sourceID, plugin string, ins *agent.Installed) string {
	return fmt.Sprintf("%s/%s/%s@%s", sourceID, plugin, ins.Component, ins.AgentID)
}

// hashScheme prefixes hashes produced by the current, path-aware algorithm.
// Records written before it existed carry a bare hex digest computed from file
// contents alone; hashMatches recognizes those and compares them the old way,
// so upgrading equipr does not make every installed target look locally
// modified. Re-applied records are rewritten in the current scheme.
const hashScheme = "t1:"

// hashOf computes a content hash of an installed source (dir or file) so
// updates can detect local modifications (spec §10.3). A symlink is resolved
// first so a symlinked skill directory hashes the content it points at.
//
// For a directory the relative path of each file is mixed in alongside its
// contents, so a rename, a moved file, or an added empty file is detectable —
// hashing contents alone made those changes invisible. A single file hashes its
// contents only, because a command is installed under a different name than its
// source (commands/x.md becomes x/SKILL.md) and must still compare equal.
func hashOf(path string) string {
	sum, ok := treeHash(path)
	if !ok {
		return ""
	}
	return hashScheme + sum
}

// hashMatches reports whether path still matches the hash recorded for it,
// honoring both the current and the legacy hash schemes.
func hashMatches(recorded, path string) bool {
	if recorded == "" {
		return false
	}
	if strings.HasPrefix(recorded, hashScheme) {
		return hashOf(path) == recorded
	}
	sum, ok := legacyHash(path)
	return ok && sum == recorded
}

func treeHash(path string) (string, bool) {
	h := sha256.New()
	info, err := os.Lstat(path)
	if err != nil {
		return "", false
	}
	if info.Mode()&os.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return "", false
		}
		return treeHash(resolved)
	}
	if !info.IsDir() {
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", false
		}
		h.Write(raw)
		return hex.EncodeToString(h.Sum(nil)), true
	}

	var rels []string
	err = filepath.Walk(path, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if fi.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(path, p)
		if rerr != nil {
			return rerr
		}
		rels = append(rels, rel)
		return nil
	})
	if err != nil {
		return "", false
	}
	sort.Strings(rels)
	for _, rel := range rels {
		io.WriteString(h, filepath.ToSlash(rel))
		h.Write([]byte{0})
		if raw, err := os.ReadFile(filepath.Join(path, rel)); err == nil {
			h.Write(raw)
		}
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), true
}

// legacyHash reproduces the pre-t1 algorithm: file contents concatenated in
// walk order, with no path information mixed in.
func legacyHash(path string) (string, bool) {
	h := sha256.New()
	info, err := os.Lstat(path)
	if err != nil {
		return "", false
	}
	if info.Mode()&os.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return "", false
		}
		return legacyHash(resolved)
	}
	if info.IsDir() {
		filepath.Walk(path, func(p string, fi os.FileInfo, err error) error {
			if err != nil || fi.IsDir() {
				return nil
			}
			f, err := os.Open(p)
			if err != nil {
				return nil
			}
			defer f.Close()
			io.Copy(h, f)
			return nil
		})
	} else {
		f, err := os.Open(path)
		if err == nil {
			defer f.Close()
			io.Copy(h, f)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), true
}
