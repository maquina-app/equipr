// Package errcode defines sentinel errors shared between internal packages and
// the CLI so `equipr` can map failures to documented process exit codes (spec
// §14 — the brief does not give exact numbers, so the mapping is defined in
// cmd/equipr/exitcode.go and documented in the README).
package errcode

import "errors"

// ErrNotFound marks a source, plugin, or component that does not exist. It maps
// to exit code 2.
var ErrNotFound = errors.New("not found")

// ErrConflict marks a refusal to overwrite something equipr does not own: a
// --on-conflict=fail abort, a git-tracked project .mcp.json, or an add whose
// derived source id belongs to another origin. It maps to exit code 3. A
// conflict the user declined at the prompt is not an error: the run notes it
// as skipped and continues, so it reaches exit 0.
var ErrConflict = errors.New("conflict")

// ErrEnv marks an environment problem: an agent with no verified project
// layout, a lock that could not be acquired in time, git missing when it was
// explicitly needed. It maps to exit code 4.
var ErrEnv = errors.New("environment")
