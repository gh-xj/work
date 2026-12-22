package workcli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuiltinPriorityEvidenceNextRunParent(t *testing.T) {
	store := newStore(t) // default config declares nothing
	mustRun(t, store, "new", "Epic", "priority=P0")
	mustRun(t, store, "new", "Task", "parent=W-0001", "next_run=2026-12-30T09:00:00Z", "evidence=https://example.test/pr/1")
	var m struct {
		Item map[string]any `json:"item"`
	}
	json.Unmarshal([]byte(mustRun(t, store, "--json", "show", "W-0002").stdout), &m)
	if m.Item["parent"] != "W-0001" || m.Item["next_run"] != "2026-12-30T09:00:00Z" {
		t.Errorf("item = %v", m.Item)
	}
	if ev, _ := m.Item["evidence"].([]any); len(ev) != 1 {
		t.Errorf("evidence = %v", m.Item["evidence"])
	}
	mustFail(t, store, "set", "W-0002", "next_run=someday")
	mustFail(t, store, "set", "W-0002", "parent=W-0099") // refs are checked
	mustRun(t, store, "check")
}

func TestDoneEvidence(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "ship")
	mustRun(t, store, "done", "W-0001", "merged", "--evidence", "https://example.test/pr/9", "--evidence", "abc1234")
	mustRun(t, store, "set", "W-0001", "evidence+=abc1234") // no duplicate
	var m struct {
		Item map[string]any `json:"item"`
	}
	json.Unmarshal([]byte(mustRun(t, store, "--json", "show", "W-0001").stdout), &m)
	ev, _ := m.Item["evidence"].([]any)
	if len(ev) != 2 || ev[0] != "https://example.test/pr/9" || ev[1] != "abc1234" || m.Item["result"] != "merged" {
		t.Errorf("item = %v", m.Item)
	}
	// evidence is filterable like any list
	got := ids(mustRun(t, store, "ls", "-a", "-w", "evidence~example.test", "--cols", "id").stdout)
	if len(got) != 1 {
		t.Errorf("got %v", got)
	}
}

// A store that declared these keys itself before they became core keeps its type.
func TestEarlierDeclarationsOfNewCoreFieldsStillWork(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "config.yaml"), "version: 1\nfields:\n  evidence:\n    type: line\n  next_run:\n    type: line\n")
	mustRun(t, store, "new", "x", "evidence=see PR", "next_run=weekly")
	mustRun(t, store, "check")
	if r := mustFail(t, store, "done", "W-0001", "--evidence", "more"); !strings.Contains(r.stderr, "not a list") {
		t.Errorf("stderr = %q", r.stderr)
	}
}
