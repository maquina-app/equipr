package agent

import "path/filepath"

// openCode: global skills ~/.config/opencode/skills/, config dir ~/.config/opencode/.
// Mechanism: symlink (spec §10.2; OpenCode dereferences symlinks at any depth).
var openCode = &Agent{
	ID:          OpenCode,
	DisplayName: "OpenCode",
	SkillsDir:   func(home string) string { return filepath.Join(home, ".config", "opencode", "skills") },
	Mechanism:   MechanismSymlink,
	Binary:      "opencode",
	ConfigDir:   func(home string) string { return filepath.Join(home, ".config", "opencode") },
}
