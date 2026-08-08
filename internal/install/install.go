// Package install orchestrates installing components into target agents,
// writing install records under the equipr state lock.
package install

import (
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
	Home       string
	State      *state.Store
	Agents     []*agent.Agent    // target agents, already detected + selected
	Components []model.Component // components to install
	SourceID   string
	Plugin     *model.Plugin
	SourceDir  string // local dir of the plugin's content

	// Policy is how a locally-modified (or pre-existing) target is handled
	// (spec §10.3 --on-conflict). It mirrors update's ConflictPolicy. When empty
	// it defaults to ConflictPrompt.
	Policy ConflictPolicy
	// ConfirmConflict decides whether to overwrite a conflicting target under
	// ConflictPrompt. It returns true to overwrite. When nil and Policy is
	// prompt, conflicts resolve to skip (safe default for non-interactive use).
	ConfirmConflict func(rec *state.InstallRecord) (bool, error)
}

// Result reports what this run installed. Records holds only the placements
// made by this invocation — not the whole manifest.
type Result struct {
	Records []*state.InstallRecord
}

// Run installs each component into each agent, then persists install records.
// The lock is held for the whole operation. Before overwriting a target that is
// locally modified (or was not installed by us), the --on-conflict policy is
// applied instead of silently overwriting. MCP components are excluded from the
// conflict check (a targeted single-key merge only touches the key we own).
func Run(p Params) (*Result, error) {
	lock, err := p.State.Lock()
	if err != nil {
		return nil, err
	}
	defer lock.Unlock()

	existing, err := p.State.Load()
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
	// Start from records not owned by this source/plugin so we don't duplicate
	// on re-install.
	kept := filterOut(existing, p.SourceID, p.Plugin.Name)

	installed := make([]*agent.Installed, 0, len(p.Agents)*len(p.Components))
	// Records preserved when a conflict is skipped (mirrors update: a declined
	// overwrite leaves the prior record in place rather than dropping it).
	var skipped []*state.InstallRecord
	for _, a := range p.Agents {
		for _, c := range p.Components {
			// Conflict check: skip MCP (targeted single-key merge is idempotent).
			if c.Type != model.ComponentMCP {
				prior := priorByKey[componentKey(a.ID, c)]
				target := a.TargetPath(p.Home, c)
				if conflictAtInstall(prior, target) {
					overwrite, err := resolveInstallConflict(p, prior,
						fmt.Sprintf("%s/%s (%s) - %s", p.Plugin.Name, c.Name, a.ID, target))
					if err != nil {
						return nil, err
					}
					if !overwrite {
						// user declined / policy skip: leave target alone, keep its record
						if prior != nil {
							skipped = append(skipped, prior)
						}
						continue
					}
				}
			}

			var placement *agent.Installed
			switch c.Type {
			case model.ComponentSkill:
				placement, err = a.InstallSkill(p.Home, p.SourceDir, c)
			case model.ComponentCommand:
				placement, err = a.InstallCommand(p.Home, p.SourceDir, c)
			case model.ComponentMCP:
				entry, ok := mcpByName(p.Plugin.MCPServers, c.Name)
				if !ok {
					return nil, fmt.Errorf("%w: MCP server %q in plugin %q", errcode.ErrNotFound, c.Name, p.Plugin.Name)
				}
				placement, err = a.InstallMCP(p.Home, entry)
			default:
				continue
			}
			if err != nil {
				return nil, err
			}
			installed = append(installed, placement)
		}
	}

	fresh := make([]*state.InstallRecord, 0, len(installed))
	for _, ins := range installed {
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
			InstalledAt:   timeNow(),
		}
		fresh = append(fresh, rec)
	}

	kept = append(kept, fresh...)
	kept = append(kept, skipped...)

	if err := p.State.Save(kept); err != nil {
		return nil, err
	}
	return &Result{Records: fresh}, nil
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
