package workcli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readEvents returns the (op, id, actor) triples in events.jsonl.
func readEvents(t *testing.T, store string) [][3]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(store, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var out [][3]string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var ev struct{ Op, ID, Actor string }
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("bad event line %q: %v", line, err)
		}
		out = append(out, [3]string{ev.Op, ev.ID, ev.Actor})
	}
	return out
}

// Every write path must append exactly one event per item written, so a new
// path that bypasses the log fails here.
func TestEveryWritePathLogsAnEvent(t *testing.T) {
	store := newStore(t)
	step := func(name string, want [][3]string, fn func()) {
		t.Helper()
		before := len(readEventsOrNil(store))
		fn()
		all := readEvents(t, store)
		got := all[before:]
		if len(got) != len(want) {
			t.Fatalf("%s: %d new events %v, want %v", name, len(got), got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s: event %d = %v, want %v", name, i, got[i], want[i])
			}
		}
	}
	a := func(args ...string) { mustRun(t, store, append([]string{"--actor", "al"}, args...)...) }
	step("new", [][3]string{{"new", "W-0001", "al"}}, func() { a("new", "one") })
	step("set", [][3]string{{"set", "W-0001", "al"}}, func() { a("set", "W-0001", "next=x") })
	step("claim", [][3]string{{"claim", "W-0001", "al"}}, func() { a("claim", "W-0001") })
	step("release", [][3]string{{"release", "W-0001", "al"}}, func() { a("release", "W-0001") })
	step("ask", [][3]string{{"ask", "W-0001", "al"}}, func() { a("ask", "W-0001", "ok?", "--options", "y|n") })
	step("answer", [][3]string{{"answer", "W-0001", "al"}}, func() { a("answer", "W-0001", "1") })
	step("done", [][3]string{{"done", "W-0001", "al"}}, func() { a("done", "W-0001", "fin") })
	step("new --batch", [][3]string{{"new", "W-0002", "al"}, {"new", "W-0003", "al"}}, func() {
		r := runStdin(t, store, `{"title":"b1"}`+"\n"+`{"title":"b2"}`+"\n", "--actor", "al", "new", "--batch")
		if r.code != 0 {
			t.Fatal(r.stderr)
		}
	})
	step("set --batch", [][3]string{{"set", "W-0002", "al"}, {"set", "W-0003", "al"}}, func() {
		r := runStdin(t, store, `{"id":"W-0002","next":"n"}`+"\n"+`{"id":"W-0003","next":"n"}`+"\n", "--actor", "al", "set", "--batch")
		if r.code != 0 {
			t.Fatal(r.stderr)
		}
	})
	// read-only commands and board.auto never write events
	step("reads", nil, func() {
		mustRun(t, store, "ls")
		mustRun(t, store, "check")
		mustRun(t, store, "board", "-o", "-")
	})
}

func readEventsOrNil(store string) [][3]string {
	raw, err := os.ReadFile(filepath.Join(store, "events.jsonl"))
	if err != nil {
		return nil
	}
	return make([][3]string, strings.Count(string(raw), "\n"))
}
