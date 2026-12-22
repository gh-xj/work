package workcli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHistory(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "--actor", "alice", "new", "Ship it", "label=api")
	mustRun(t, store, "--actor", "alice", "set", "W-0001", "next=write tests", "label+=cli")
	mustRun(t, store, "--actor", "alice", "claim", "W-0001")
	mustRun(t, store, "--actor", "alice", "set", "W-0001", "next=review")
	mustRun(t, store, "--actor", "alice", "done", "W-0001", "shipped", "--evidence", "abc123")
	mustRun(t, store, "new", "Other")

	var h struct {
		ID     string `json:"id"`
		Events []struct {
			TS      string `json:"ts"`
			Actor   string `json:"actor"`
			Op      string `json:"op"`
			ID      string `json:"id"`
			Summary string `json:"summary"`
		} `json:"events"`
	}
	if err := json.Unmarshal([]byte(mustRun(t, store, "--json", "history", "W-0001").stdout), &h); err != nil {
		t.Fatal(err)
	}
	var ops []string
	for _, e := range h.Events {
		ops = append(ops, e.Op)
		if e.ID != "W-0001" || e.TS == "" || e.Actor != "alice" {
			t.Errorf("bad event %+v", e)
		}
	}
	if got := strings.Join(ops, ","); got != "new,set,claim,set,done" {
		t.Fatalf("ops = %s", got)
	}
	want := []string{"created: Ship it", "next=write tests; labels +cli", "claimant=alice", "next: write tests→review", "result=shipped; status: active→done"}
	for i, w := range want {
		if !strings.Contains(h.Events[i].Summary, strings.Split(w, "; ")[0]) {
			t.Errorf("event %d summary %q lacks %q", i, h.Events[i].Summary, w)
		}
	}
	if !strings.Contains(h.Events[4].Summary, "evidence +abc123") && !strings.Contains(h.Events[4].Summary, "evidence=[abc123]") {
		t.Errorf("done summary: %q", h.Events[4].Summary)
	}

	plain := mustRun(t, store, "history", "W-0001", "--limit", "2").stdout
	lines := strings.Split(strings.TrimSpace(plain), "\n")
	if len(lines) != 2 || !strings.Contains(lines[1], "\talice\tdone\t") {
		t.Errorf("plain history = %q", plain)
	}

	// the log is plain JSONL in the store, one line per write
	raw, _ := os.ReadFile(filepath.Join(store, "events.jsonl"))
	if n := strings.Count(string(raw), "\n"); n != 6 {
		t.Errorf("events.jsonl has %d lines, want 6", n)
	}
	// history of an item that was never logged but exists: empty, ok
	os.Remove(filepath.Join(store, "events.jsonl"))
	if out := mustRun(t, store, "history", "W-0002").stdout; out != "" {
		t.Errorf("history without a log = %q", out)
	}
	mustFail(t, store, "history", "W-0099")
}

func TestHistoryIgnoresBadLinesAndCrossStore(t *testing.T) {
	a, b := twoStores(t)
	mustRun(t, b, "--actor", "bob", "set", "W-0001", "next=x")
	f, _ := os.OpenFile(filepath.Join(b, "events.jsonl"), os.O_APPEND|os.O_WRONLY, 0o644)
	f.WriteString("not json\n")
	f.Close()
	out := mustRun(t, a, "history", "b:W-0001").stdout
	if strings.Count(out, "\n") != 2 || !strings.Contains(out, "bob") {
		t.Errorf("history = %q", out)
	}
}

func TestBatchAndOpsAreLogged(t *testing.T) {
	store := newStore(t)
	runStdin(t, store, `{"title":"one"}`+"\n", "new", "--batch")
	runStdin(t, store, `{"id":"W-0001","next":"n"}`+"\n", "set", "--batch")
	mustRun(t, store, "--actor", "a", "ask", "W-0001", "ok?", "--options", "yes|no")
	mustRun(t, store, "answer", "W-0001", "1")
	out := mustRun(t, store, "history", "W-0001").stdout
	for _, op := range []string{"\tnew\t", "\tset\t", "\task\t", "\tanswer\t"} {
		if !strings.Contains(out, op) {
			t.Errorf("history lacks %q:\n%s", op, out)
		}
	}
}
