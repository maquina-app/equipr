// Package version implements the version-resolution cascade from equipr spec §7.
//
// Cascade authority (highest first): plugin.json version → marketplace entry
// version → git SHA → archive digest → "unknown".
//
// Not every version string in the cascade is guaranteed to be valid semver.
// The spec requires treating comparison failures as "versions differ, can't
// rank them" rather than as an error.
package version

import (
	"strings"

	"github.com/Masterminds/semver/v3"
)

// Unknown is returned when no version candidate is resolvable.
const Unknown = "unknown"

// Resolve returns the first non-empty candidate in the given order of
// authority. If all are empty, it returns version.Unknown.
func Resolve(candidates ...string) string {
	for _, c := range candidates {
		if s := strings.TrimSpace(c); s != "" {
			return s
		}
	}
	return Unknown
}

// CompareResult describes the outcome of comparing two versions.
type CompareResult int

const (
	// Incomparable means at least one version is not valid semver, so no
	// ordering can be established ("versions differ, can't rank them").
	Incomparable CompareResult = iota
	// Less means a < b.
	Less
	// Equal means a == b.
	Equal
	// Greater means a > b.
	Greater
)

// Compare compares two version strings with semver semantics. If either is not
// valid semver, it returns Incomparable rather than an error (spec §7).
func Compare(a, b string) CompareResult {
	va, errA := semver.NewVersion(a)
	vb, errB := semver.NewVersion(b)
	if errA != nil || errB != nil {
		return Incomparable
	}
	switch va.Compare(vb) {
	case -1:
		return Less
	case 0:
		return Equal
	default:
		return Greater
	}
}
