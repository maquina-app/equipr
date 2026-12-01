package agent

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/maquina-app/equipr/internal/model"
)

// Installed describes where a component was placed, used to build an
// InstallRecord.
type Installed struct {
	AgentID       ID
	Component     string
	ComponentType model.ComponentType
	Mechanism     Mechanism
	Target        string // installed path (for commands: .../<name>/SKILL.md)
	SourcePath    string // origin path (copied from, or symlink target)
}

// InstallSkill places a skill component for the agent, returning the placement.
func (a *Agent) InstallSkill(scope Scope, srcDir string, comp model.Component) (*Installed, error) {
	source := filepath.Join(srcDir, comp.Path)
	info, err := os.Stat(source)
	if err != nil {
		return nil, fmt.Errorf("skill source %s: %w", source, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("skill source %s is not a directory", source)
	}

	skillsDir, err := a.SkillsDirIn(scope)
	if err != nil {
		return nil, err
	}
	target := filepath.Join(skillsDir, comp.Name)
	if err := removeTarget(target); err != nil {
		return nil, err
	}

	switch a.Mechanism {
	case MechanismCopy:
		if err := copyDir(source, target); err != nil {
			return nil, err
		}
	case MechanismSymlink:
		if err := os.MkdirAll(skillsDir, 0o755); err != nil {
			return nil, err
		}
		if err := os.Symlink(source, target); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unknown mechanism %q", a.Mechanism)
	}

	return &Installed{
		AgentID:       a.ID,
		Component:     comp.Name,
		ComponentType: model.ComponentSkill,
		Mechanism:     a.Mechanism,
		Target:        target,
		SourcePath:    source,
	}, nil
}

// InstallCommand places a command component, normalizing it to
// <name>/SKILL.md everywhere (spec §9.4).
func (a *Agent) InstallCommand(scope Scope, srcDir string, comp model.Component) (*Installed, error) {
	source := filepath.Join(srcDir, comp.Path)
	if _, err := os.Stat(source); err != nil {
		return nil, fmt.Errorf("command source %s: %w", source, err)
	}

	skillsDir, err := a.SkillsDirIn(scope)
	if err != nil {
		return nil, err
	}
	targetDir := filepath.Join(skillsDir, comp.Name)
	target := filepath.Join(targetDir, "SKILL.md")
	if err := removeTarget(targetDir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return nil, err
	}

	switch a.Mechanism {
	case MechanismCopy:
		if err := copyFile(source, target); err != nil {
			return nil, err
		}
	case MechanismSymlink:
		// A flat command file can't be symlinked as a whole directory, so
		// create the real <name>/ dir and symlink only the SKILL.md file.
		if err := os.Symlink(source, target); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unknown mechanism %q", a.Mechanism)
	}

	return &Installed{
		AgentID:       a.ID,
		Component:     comp.Name,
		ComponentType: model.ComponentCommand,
		Mechanism:     a.Mechanism,
		Target:        target,
		SourcePath:    source,
	}, nil
}

// removeTarget deletes an existing target (file, dir, or symlink) so installs
// are idempotent. A non-existent target is a no-op.
func removeTarget(path string) error {
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	return os.RemoveAll(path)
}

// copyDir recursively copies src to dst.
func copyDir(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("copyDir: %s is not a dir", src)
	}
	return filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case fi.IsDir():
			return os.MkdirAll(target, 0o755)
		case fi.Mode()&os.ModeSymlink != 0:
			dest, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(dest, target)
		default:
			return copyFile(p, target)
		}
	})
}

// copyFile copies src to dst, carrying the source's permission bits across so
// that a skill shipping helper scripts stays executable after install.
func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	mode := os.FileMode(0o644)
	if fi, err := in.Stat(); err == nil {
		mode = fi.Mode().Perm()
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	// O_CREATE honors mode only when the file is new; force it for a rewrite.
	return os.Chmod(dst, mode)
}
