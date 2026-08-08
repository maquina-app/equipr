package main

import (
	"encoding/json"
	"testing"
)

// TestJSONScripting exercises the --json output of every mutating/reporting
// command through one add → install → update → uninstall → remove flow.
func TestJSONScripting(t *testing.T) {
	fakeEnv(t)
	fixture := makeGitFixture(t)

	// add --json
	out, err := executeOut(t, "add", fixture, "--json")
	if err != nil {
		t.Fatalf("add --json: %v\n%s", err, out)
	}
	var added struct {
		Source struct {
			ID          string `json:"id"`
			Kind        string `json:"kind"`
			PluginCount int    `json:"plugin_count"`
		} `json:"source"`
	}
	if err := json.Unmarshal([]byte(out), &added); err != nil {
		t.Fatalf("add --json invalid: %v\n%s", err, out)
	}
	if added.Source.ID == "" || added.Source.Kind != "git" || added.Source.PluginCount != 1 {
		t.Errorf("add --json = %+v", added.Source)
	}
	sourceID := added.Source.ID

	// install --json
	out, err = executeOut(t, "install", sourceID+"/demo", "--json", "--yes", "-a", "claude-code")
	if err != nil {
		t.Fatalf("install --json: %v\n%s", err, out)
	}
	var installed struct {
		Installed []struct {
			Agent     string `json:"agent"`
			Component string `json:"component"`
			Mechanism string `json:"mechanism"`
		} `json:"installed"`
	}
	if err := json.Unmarshal([]byte(out), &installed); err != nil {
		t.Fatalf("install --json invalid: %v\n%s", err, out)
	}
	if len(installed.Installed) != 1 || installed.Installed[0].Agent != "claude-code" {
		t.Errorf("install --json = %+v", installed.Installed)
	}

	// update --json (no changes to fetch, should still report)
	out, err = executeOut(t, "update", "--json")
	if err != nil {
		t.Fatalf("update --json: %v\n%s", err, out)
	}
	var upd struct {
		DryRun  bool `json:"dry_run"`
		Changes []struct {
			Kind string `json:"kind"`
		} `json:"changes"`
		Counts map[string]int `json:"counts"`
	}
	if err := json.Unmarshal([]byte(out), &upd); err != nil {
		t.Fatalf("update --json invalid: %v\n%s", err, out)
	}
	if upd.DryRun || len(upd.Changes) == 0 {
		t.Errorf("update --json = %+v", upd)
	}

	// uninstall --json
	out, err = executeOut(t, "uninstall", sourceID+"/demo", "--json")
	if err != nil {
		t.Fatalf("uninstall --json: %v\n%s", err, out)
	}
	var rem struct {
		Removed []struct {
			Agent string `json:"agent"`
		} `json:"removed"`
	}
	if err := json.Unmarshal([]byte(out), &rem); err != nil {
		t.Fatalf("uninstall --json invalid: %v\n%s", err, out)
	}
	if len(rem.Removed) != 1 {
		t.Errorf("uninstall --json = %+v", rem.Removed)
	}

	// remove --json (with an orphaned record left from uninstall? no — uninstall
	// already dropped it, so this is a plain remove).
	out, err = executeOut(t, "remove", sourceID, "--json")
	if err != nil {
		t.Fatalf("remove --json: %v\n%s", err, out)
	}
	var removed struct {
		Source struct {
			ID string `json:"id"`
		} `json:"removed_source"`
		Purge          bool `json:"purge"`
		DroppedRecords int  `json:"dropped_records"`
	}
	if err := json.Unmarshal([]byte(out), &removed); err != nil {
		t.Fatalf("remove --json invalid: %v\n%s", err, out)
	}
	if removed.Source.ID != sourceID {
		t.Errorf("remove --json = %+v", removed)
	}
}
