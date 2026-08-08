// Package errcode defines sentinel errors shared between internal packages and
// the CLI so `equipr` can map failures to documented process exit codes (spec
// §14 — the brief does not give exact numbers, so the mapping is defined in
// cmd/equipr/exitcode.go and documented in the README).
package errcode

import "errors"

// ErrNotFound marks a source, plugin, or component that does not exist. It maps
// to exit code 2.
var ErrNotFound = errors.New("not found")

// ErrConflict marks a --on-conflict=fail abort (or a conflict the user
// declined). It maps to exit code 3.
var ErrConflict = errors.New("conflict")
