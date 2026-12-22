package workcli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func day(offset int) string { return time.Now().AddDate(0, 0, offset).Format("2006-01-02") }

func TestWatchAndWaitingStatuses(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "keep an eye")
	mustRun(t, store, "new", "wait for vendor")
	mustRun(t, store, "set", "W-0001", "status=watch")
	mustRun(t, store, "set", "W-0002", "status=waiting", "blocked_on=vendor")
	mustRun(t, store, "check")

	// open statuses: shown by ls without -a, and by their built-in views
	if got := ids(mustRun(t, store, "ls", "--cols", "id").stdout); !eq(got, []string{"W-0001", "W-0002"}) {
		t.Errorf("ls = %v", got)
	}
	if got := ids(mustRun(t, store, "view", "watch", "--cols", "id").stdout); !eq(got, []string{"W-0001"}) {
		t.Errorf("view watch = %v", got)
	}
	if got := ids(mustRun(t, store, "view", "waiting", "--cols", "id").stdout); !eq(got, []string{"W-0002"}) {
		t.Errorf("view waiting = %v", got)
	}
	// claiming keeps the status; done closes either
	mustRun(t, store, "--actor", "a", "claim", "W-0001")
	if got := ids(mustRun(t, store, "view", "watch", "--cols", "id").stdout); !eq(got, []string{"W-0001"}) {
		t.Errorf("claim moved a watch item: %v", got)
	}
	mustRun(t, store, "--actor", "a", "release", "W-0001")
	mustRun(t, store, "done", "W-0002", "arrived")
	mustFail(t, store, "set", "W-0001", "status=parked")
	mustRun(t, store, "board", "-o", "-")
}

func TestDueView(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "late", "deadline="+day(-3))
	mustRun(t, store, "new", "today", "deadline="+day(0))
	mustRun(t, store, "new", "soon", "deadline="+day(5))
	mustRun(t, store, "new", "later", "deadline="+day(30))
	mustRun(t, store, "new", "undated")
	mustRun(t, store, "new", "closed", "deadline="+day(-1))
	mustRun(t, store, "done", "W-0006")
	mustRun(t, store, "new", "watching", "deadline="+day(2), "status=watch")

	got := ids(mustRun(t, store, "view", "due", "--cols", "id").stdout)
	if want := []string{"W-0001", "W-0002", "W-0007", "W-0003"}; !eq(got, want) { // by deadline
		t.Errorf("due = %v want %v", got, want)
	}
	out := mustRun(t, store, "view", "due").stdout
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if !strings.Contains(lines[0], day(-3)+" (overdue)") || strings.Contains(lines[1], "overdue") {
		t.Errorf("overdue flag wrong:\n%s", out)
	}
	if got := ids(mustRun(t, store, "view", "due", "--days", "0", "--cols", "id").stdout); !eq(got, []string{"W-0001", "W-0002"}) {
		t.Errorf("--days 0 = %v", got)
	}
	if got := ids(mustRun(t, store, "view", "due", "--days", "60", "--cols", "id").stdout); !eq(got, []string{"W-0001", "W-0002", "W-0007", "W-0003", "W-0004"}) {
		t.Errorf("--days 60 = %v", got)
	}
	if got := ids(mustRun(t, store, "view", "due", "--limit", "1", "--cols", "id").stdout); !eq(got, []string{"W-0001"}) {
		t.Errorf("--limit = %v", got)
	}
	var m struct {
		Items []map[string]any `json:"items"`
	}
	json.Unmarshal([]byte(mustRun(t, store, "--json", "--fields", "id,overdue", "view", "due").stdout), &m)
	if len(m.Items) != 4 || m.Items[0]["overdue"] != true || m.Items[1]["overdue"] != false {
		t.Errorf("json = %v", m.Items)
	}
	mustFail(t, store, "view", "ready", "--days", "3")
	mustFail(t, store, "view", "due", "--days", "-1")
	if names := mustRun(t, store, "view").stdout; !strings.Contains(names, "due\t") {
		t.Errorf("view list lacks due:\n%s", names)
	}
}

// A store's own `due` view wins over the built-in one, and a deadline it
// declared itself with another type keeps working.
func TestConfiguredDueViewWins(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "config.yaml"), "version: 1\nviews:\n  due: [priority=P0]\nfields:\n  deadline:\n    type: line\n")
	mustRun(t, store, "new", "a", "priority=P0", "deadline=whenever")
	mustRun(t, store, "new", "b", "deadline="+day(0))
	if got := ids(mustRun(t, store, "view", "due", "--cols", "id").stdout); !eq(got, []string{"W-0001"}) {
		t.Errorf("due = %v", got)
	}
	mustRun(t, store, "check")
	mustFail(t, store, "view", "due", "--days", "3")
}
