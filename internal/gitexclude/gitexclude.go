// Package gitexclude keeps project-scope installs out of git by maintaining a
// fenced, equipr-owned block in the repository's info/exclude file. It never
// touches .gitignore, and never changes a byte outside its own block — the same
// rule internal/mcpmerge follows for agent configs.
package gitexclude

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gofrs/flock"
	"github.com/maquina-app/equipr/internal/errcode"
)

// Every root gets its own block, named by the root's absolute path in both
// markers:
//
//	# >>> equipr (managed) /path/to/worktree >>>
//	/.claude/skills/better-stimulus/
//	/.equipr/
//	# <<< equipr (managed) /path/to/worktree <<<
//
// Per-root blocks are needed because git keeps info/exclude in the common git
// dir: every linked worktree of a repository reads the same file, so a single
// block would be rewritten by whichever worktree synced last.
const (
	beginPrefix = "# >>> equipr (managed) "
	beginSuffix = " >>>"
	endPrefix   = "# <<< equipr (managed) "
	endSuffix   = " <<<"
)

// BeginMarker and EndMarker return the fence lines for root's block.
func BeginMarker(root string) string { return beginPrefix + root + beginSuffix }
func EndMarker(root string) string   { return endPrefix + root + endSuffix }

// ErrNoGit means git is not installed or not on $PATH.
var ErrNoGit = fmt.Errorf("%w: git not found on $PATH", errcode.ErrEnv)

// Repo is a project root inside a git work tree, with the exclude file that
// applies to it.
type Repo struct {
	Root string
	// ExcludeFile is the absolute path of the info/exclude git reads for this
	// work tree. It is asked of git rather than derived from a .git directory:
	// a linked worktree's .git is a file, and its exclude file is the main
	// repository's (git keeps info/ in the common dir, shared by all worktrees).
	ExcludeFile string
}

// Resolve returns the Repo for root, or (nil, nil) when root is not inside a
// git work tree. It returns ErrNoGit when git itself is unavailable.
func Resolve(root string) (*Repo, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, ErrNoGit
	}
	out, err := git(root, "rev-parse", "--is-inside-work-tree")
	if err != nil || strings.TrimSpace(out) != "true" {
		return nil, nil
	}
	p, err := git(root, "rev-parse", "--git-path", "info/exclude")
	if err != nil {
		return nil, fmt.Errorf("resolve info/exclude in %s: %w", root, err)
	}
	p = strings.TrimSpace(p)
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	return &Repo{Root: root, ExcludeFile: filepath.Clean(p)}, nil
}

// Tracked reports whether rel (relative to the repo root) is tracked by git.
func (r *Repo) Tracked(rel string) bool {
	_, err := git(r.Root, "ls-files", "--error-unmatch", "--", rel)
	return err == nil
}

// Ignored reports whether rel is ignored by any of git's ignore sources.
func (r *Repo) Ignored(rel string) bool {
	_, err := git(r.Root, "check-ignore", "-q", "--no-index", "--", rel)
	return err == nil
}

// HasBlock reports whether the exclude file holds this root's block.
func (r *Repo) HasBlock() bool {
	raw, err := os.ReadFile(r.ExcludeFile)
	if err != nil {
		return false
	}
	blocks, err := parseBlocks(raw)
	if err != nil {
		return false
	}
	for _, b := range blocks {
		if b.root == r.Root {
			return true
		}
	}
	return false
}

// Sync rewrites this root's block to hold exactly patterns (an empty set
// removes it), creating the exclude file if needed, and returns the number of
// patterns written. Blocks of roots that no longer exist on disk are pruned in
// the same write: a deleted worktree leaves its block behind, and this is what
// cleans it up without a separate command.
//
// The file is shared by every worktree of the repository, so the
// read-modify-write runs under a lock next to it.
func (r *Repo) Sync(patterns []string) (int, error) {
	if err := os.MkdirAll(filepath.Dir(r.ExcludeFile), 0o755); err != nil {
		return 0, err
	}
	fl := flock.New(r.ExcludeFile + ".equipr.lock")
	if err := fl.Lock(); err != nil {
		return 0, fmt.Errorf("lock %s: %w", r.ExcludeFile, err)
	}
	defer fl.Unlock()

	raw, err := os.ReadFile(r.ExcludeFile)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	lines := normalizePatterns(patterns)
	out, err := Render(raw, r.Root, lines)
	if err == nil {
		out, err = Prune(out, func(root string) bool {
			_, statErr := os.Stat(root)
			return root == r.Root || statErr == nil
		})
	}
	if err != nil {
		return 0, fmt.Errorf("%s: %w", r.ExcludeFile, err)
	}
	if bytes.Equal(out, raw) {
		return len(lines), nil
	}
	if err := writeAtomic(r.ExcludeFile, out); err != nil {
		return 0, err
	}
	return len(lines), nil
}

// Render returns existing with root's block set to lines. An existing block is
// replaced where it stands; a new one is appended. Empty lines removes the
// block. Every byte outside that block — other roots' blocks included — is
// preserved.
func Render(existing []byte, root string, lines []string) ([]byte, error) {
	blocks, err := parseBlocks(existing)
	if err != nil {
		return nil, err
	}
	var body []byte
	if len(lines) > 0 {
		var b bytes.Buffer
		b.WriteString(BeginMarker(root) + "\n")
		for _, l := range lines {
			b.WriteString(l + "\n")
		}
		b.WriteString(EndMarker(root) + "\n")
		body = b.Bytes()
	}
	for _, blk := range blocks {
		if blk.root == root {
			out := append([]byte{}, existing[:blk.start]...)
			out = append(out, body...)
			return append(out, existing[blk.end:]...), nil
		}
	}
	if body == nil {
		return existing, nil
	}
	out := append([]byte{}, existing...)
	if len(out) > 0 && out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	return append(out, body...), nil
}

// Prune drops every block whose root keep rejects.
func Prune(existing []byte, keep func(root string) bool) ([]byte, error) {
	blocks, err := parseBlocks(existing)
	if err != nil {
		return nil, err
	}
	out := append([]byte{}, existing...)
	// Back to front, so earlier offsets stay valid.
	for i := len(blocks) - 1; i >= 0; i-- {
		if b := blocks[i]; !keep(b.root) {
			out = append(out[:b.start], out[b.end:]...)
		}
	}
	return out, nil
}

type span struct {
	root       string
	start, end int // byte range: Begin line through End line and its newline
}

// parseBlocks finds every equipr block. A Begin with no matching End is an
// error: guessing where the block stops could delete the user's own lines.
func parseBlocks(raw []byte) ([]span, error) {
	var out []span
	open := -1
	openRoot := ""
	pos := 0
	for pos < len(raw) {
		nl := bytes.IndexByte(raw[pos:], '\n')
		lineEnd, next := len(raw), len(raw)
		if nl >= 0 {
			lineEnd = pos + nl
			next = lineEnd + 1
		}
		line := strings.TrimRight(string(raw[pos:lineEnd]), "\r")
		switch {
		case open < 0 && strings.HasPrefix(line, beginPrefix) && strings.HasSuffix(line, beginSuffix):
			open = pos
			openRoot = strings.TrimSuffix(strings.TrimPrefix(line, beginPrefix), beginSuffix)
		case open >= 0 && line == EndMarker(openRoot):
			out = append(out, span{root: openRoot, start: open, end: next})
			open = -1
		}
		pos = next
	}
	if open >= 0 {
		return nil, fmt.Errorf("equipr block for %s has a start marker but no end marker; fix or remove it by hand", openRoot)
	}
	return out, nil
}

// normalizePatterns sorts and de-duplicates patterns so the block is stable no
// matter what order records come in.
func normalizePatterns(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range in {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// Pattern turns a root-relative path into an anchored exclude pattern: a
// leading "/" so it matches only at the root, a trailing "/" for a directory,
// and gitignore's special characters escaped so a name is matched literally.
func Pattern(rel string, dir bool) string {
	rel = filepath.ToSlash(rel)
	var b strings.Builder
	b.WriteByte('/')
	for _, c := range rel {
		switch c {
		case '\\', '*', '?', '[', ']':
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	s := b.String()
	if strings.HasSuffix(s, " ") {
		s = s[:len(s)-1] + "\\ "
	}
	if dir {
		s += "/"
	}
	return s
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	tmp, err := os.CreateTemp(dir, ".equipr-exclude-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, mode); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.Output()
	return string(out), err
}
