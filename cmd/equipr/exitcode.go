package main

import (
	"errors"
	"fmt"

	"github.com/maquina-app/equipr/internal/errcode"
)

// Process exit codes (spec §14 — the brief does not give exact numbers, so
// these are our documented choice; see README).
const (
	// ExitOK is success.
	ExitOK = 0
	// ExitError is a generic error or usage error (cobra's default).
	ExitError = 1
	// ExitNotFound is a missing source, plugin, component, or nothing to uninstall.
	ExitNotFound = 2
	// ExitConflict is a refusal to overwrite (errcode.ErrConflict): a
	// --on-conflict=fail abort, a git-tracked project .mcp.json, or an add whose
	// source id is taken by another origin. A declined overwrite is not here:
	// the run treats it as "skip" and continues (exit 0).
	ExitConflict = 3
	// ExitEnv is an environment/usage problem (e.g. HOME unset, no agents detected).
	ExitEnv = 4
	// ExitDoctor is returned by `doctor` when it found issues.
	ExitDoctor = 5
)

// exitError carries a process exit code along with an error. It is unwrapped
// by main so distinct failure classes yield distinct exit codes.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string {
	if e.err != nil {
		return e.err.Error()
	}
	return ""
}

func (e *exitError) Unwrap() error { return e.err }

// exitErr returns an error that maps to the given exit code. When err is nil the
// resulting error carries no message (useful for signalling a code-only exit,
// e.g. `doctor` found issues after already printing them).
func exitErr(code int, err error) error {
	return &exitError{code: code, err: err}
}

// errEnv returns an environment/usage error mapped to ExitEnv.
func errEnv(format string, args ...any) error {
	return exitErr(ExitEnv, fmt.Errorf(format, args...))
}

// errNotFound returns an error mapped to ExitNotFound.
func errNotFound(format string, args ...any) error {
	return exitErr(ExitNotFound, fmt.Errorf(format, args...))
}

// exitCodeFor maps an error to a process exit code. It honors an explicit
// exitError first, then known sentinel errors, then defaults to ExitError.
func exitCodeFor(err error) int {
	var ee *exitError
	if errors.As(err, &ee) {
		return ee.code
	}
	if errors.Is(err, errcode.ErrNotFound) {
		return ExitNotFound
	}
	if errors.Is(err, errcode.ErrConflict) {
		return ExitConflict
	}
	if errors.Is(err, errcode.ErrEnv) {
		return ExitEnv
	}
	return ExitError
}
