package main

import (
	"strings"
	"testing"
)

// Regression: uninstall/remove resolved agent config paths with no $HOME
// validation at all, so with HOME unset an MCP uninstall would edit a
// relative `.claude.json` in the current working directory. install/update
// checked but exited 1, while the documented environment code is 4. All
// commands that touch $HOME must fail loudly with exit 4 when it is
// unresolved, before resolving any config path.
func TestCommandsRequireHome(t *testing.T) {
	fakeEnv(t)
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")

	for _, args := range [][]string{
		{"uninstall", "demo/demo"},
		{"remove", "demo"},
		{"install", "demo/demo", "--yes"},
	} {
		_, err := execute(t, args...)
		if err == nil {
			t.Errorf("%v succeeded without HOME; should fail", args)
			continue
		}
		if got := exitCodeFor(err); got != ExitEnv {
			t.Errorf("%v exit code = %d, want %d (err %v)", args, got, ExitEnv, err)
		}
		if !strings.Contains(err.Error(), "HOME is not set") {
			t.Errorf("%v error should name the missing home: %v", args, err)
		}
	}
}
