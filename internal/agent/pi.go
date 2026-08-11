package agent

import "path/filepath"

// pi: global skills ~/.pi/agent/skills/, config dir ~/.pi/agent/.
// Mechanism: symlink (spec §10.2; Pi's own documented pattern is directory
// symlinking, and it dedupes on realpath).
var pi = &Agent{
	ID:          Pi,
	DisplayName: "Pi",
	SkillsDir:   func(home string) string { return filepath.Join(home, ".pi", "agent", "skills") },
	Mechanism:   MechanismSymlink,
	Binary:      "pi",
	ConfigDir:   func(home string) string { return filepath.Join(home, ".pi", "agent") },
}
