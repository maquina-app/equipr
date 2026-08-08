package version

import "testing"

func TestResolveCascade(t *testing.T) {
	cases := []struct {
		name       string
		candidates []string
		want       string
	}{
		{"plugin version wins", []string{"2.0.0", "1.5.0", "abc123", ""}, "2.0.0"},
		{"marketplace fallback", []string{"", "1.5.0", "abc123"}, "1.5.0"},
		{"git sha fallback", []string{"", "", "abc123"}, "abc123"},
		{"all empty -> unknown", []string{"", "", ""}, Unknown},
		{"whitespace trimmed", []string{"  2.0.0  "}, "2.0.0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Resolve(c.candidates...); got != c.want {
				t.Errorf("Resolve(%v) = %q, want %q", c.candidates, got, c.want)
			}
		})
	}
}

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want CompareResult
	}{
		{"1.0.0", "2.0.0", Less},
		{"2.0.0", "1.0.0", Greater},
		{"1.0.0", "1.0.0", Equal},
		{"1.0.0", "not-semver", Incomparable},
		{"not-semver", "1.0.0", Incomparable},
		{"abc123", "def456", Incomparable},
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
