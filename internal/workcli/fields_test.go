package workcli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestJSONFieldsProjection(t *testing.T) {
	store := typedStore(t)

	var ls struct {
		Items []map[string]any `json:"items"`
	}
	r := mustRun(t, store, "--json", "--fields", "id,status,deadline", "ls", "--sort", "deadline")
	if err := json.Unmarshal([]byte(r.stdout), &ls); err != nil {
		t.Fatal(err)
	}
	if len(ls.Items) != 4 {
		t.Fatalf("items = %d", len(ls.Items))
	}
	for _, it := range ls.Items {
		if len(it) != 3 {
			t.Errorf("item has keys %v, want exactly id,status,deadline", it)
		}
	}
	if ls.Items[0]["id"] != "W-0001" || ls.Items[0]["deadline"] != "2026-12-20" {
		t.Errorf("first = %v", ls.Items[0])
	}
	if v, ok := ls.Items[3]["deadline"]; !ok || v != nil {
		t.Errorf("missing deadline should be null, got %v (present=%v)", v, ok)
	}

	var show struct {
		Item map[string]any `json:"item"`
	}
	r = mustRun(t, store, "--json", "--fields", "title", "show", "W-0002")
	json.Unmarshal([]byte(r.stdout), &show)
	if len(show.Item) != 1 || show.Item["title"] != "beta" {
		t.Errorf("show projection = %v", show.Item)
	}

	// writes project too
	r = mustRun(t, store, "--json", "--fields", "id,status", "set", "W-0004", "stage=draft")
	show.Item = nil
	json.Unmarshal([]byte(r.stdout), &show)
	if len(show.Item) != 2 {
		t.Errorf("set projection = %v", show.Item)
	}

	// without --fields the full item comes back
	r = mustRun(t, store, "--json", "show", "W-0002")
	show.Item = nil
	json.Unmarshal([]byte(r.stdout), &show)
	if len(show.Item) < 6 {
		t.Errorf("unprojected = %v", show.Item)
	}

	// --fields without --json is a usage error
	if r := mustFail(t, store, "--fields", "id", "ls"); r.code != 2 || !strings.Contains(r.stderr, "--json") {
		t.Errorf("exit %d stderr %q", r.code, r.stderr)
	}
}

func TestBriefCompact(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "Epic", "next=ship it", "description=The long epic story.")
	mustRun(t, store, "new", "Task", "parent=W-0001", "description=Do the thing", "priority=P1")
	full := mustRun(t, store, "brief", "W-0002").stdout
	compact := mustRun(t, store, "brief", "--compact", "W-0002").stdout
	if len(compact) >= len(full) {
		t.Errorf("compact (%d) not shorter than full (%d)", len(compact), len(full))
	}
	for _, want := range []string{"W-0002 Task", "W-0001 Epic", "next: ship it", "Do the thing", "priority: P1", filepath.Join(store, "items", "W-0002.yaml")} {
		if !strings.Contains(compact, want) {
			t.Errorf("compact brief lacks %q:\n%s", want, compact)
		}
	}
	for _, not := range []string{"```yaml", "The long epic story."} {
		if strings.Contains(compact, not) {
			t.Errorf("compact brief should not contain %q", not)
		}
		if !strings.Contains(full, not) && not == "```yaml" {
			t.Errorf("full brief lost %q", not)
		}
	}
}
