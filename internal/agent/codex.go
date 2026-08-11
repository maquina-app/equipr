package agent

import "path/filepath"

// codex: global skills ~/.codex/skills/, config dir ~/.codex/.
// Mechanism: copy (spec §10.2; whole-dir symlinks reported broken for Codex).
var codex = &Agent{
	ID:          Codex,
	DisplayName: "Codex CLI",
	SkillsDir:   func(home string) string { return filepath.Join(home, ".codex", "skills") },
	Mechanism:   MechanismCopy,
	Binary:      "codex",
	ConfigDir:   func(home string) string { return filepath.Join(home, ".codex") },
}
