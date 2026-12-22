package workcli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func appendConfig(t *testing.T, store, extra string) {
	t.Helper()
	p := filepath.Join(store, "config.yaml")
	writeFile(t, p, readFile(t, p)+"\n"+extra+"\n")
}

func TestRequireActor(t *testing.T) {
	t.Setenv("WORK_ACTOR", "")
	store := newStore(t)
	mustRun(t, store, "new", "before")
	appendConfig(t, store, "require_actor: true")
	events := readFile(t, filepath.Join(store, "events.jsonl"))
	for _, args := range [][]string{
		{"new", "x"}, {"set", "W-0001", "next=a"}, {"done", "W-0001", "r"},
		{"ask", "W-0001", "q?"}, {"release", "W-0001"},
	} {
		r := run(t, store, args...)
		if r.code == 0 || !strings.Contains(r.stderr, "requires an actor") {
			t.Fatalf("%v: code %d stderr %q", args, r.code, r.stderr)
		}
	}
	if readFile(t, filepath.Join(store, "events.jsonl")) != events {
		t.Fatal("a rejected write appended an event")
	}
	mustRun(t, store, "--actor", "lane-a", "set", "W-0001", "next=a")
	t.Setenv("WORK_ACTOR", "lane-b")
	mustRun(t, store, "new", "y")
}

func TestSetHintOnUnclaimedItem(t *testing.T) {
	t.Setenv("WORK_ACTOR", "")
	store := newStore(t)
	mustRun(t, store, "new", "a")
	r := mustRun(t, store, "set", "W-0001", "next=a")
	if strings.Count(r.stderr, "no claimant") != 1 || !strings.Contains(r.stderr, "--if-match") {
		t.Fatalf("hint missing: %q", r.stderr)
	}
	if r := mustRun(t, store, "set", "W-0001", "--if-match", "2", "next=b"); r.stderr != "" {
		t.Fatalf("hint with --if-match: %q", r.stderr)
	}
	mustRun(t, store, "--actor", "me", "claim", "W-0001")
	if r := mustRun(t, store, "--actor", "me", "set", "W-0001", "next=c"); r.stderr != "" {
		t.Fatalf("hint on claimed: %q", r.stderr)
	}
}

func TestCheckStrictAndConfigGatedWarnings(t *testing.T) {
	t.Setenv("WORK_ACTOR", "")
	store := newStore(t)
	mustRun(t, store, "new", "old ready")
	// a clean default store: no new warnings, strict agrees
	if r := mustRun(t, store, "check"); strings.Contains(r.stdout, "warning:") {
		t.Fatalf("default check warned: %q", r.stdout)
	}
	mustRun(t, store, "check", "--strict")

	appendConfig(t, store, "check:\n  stale_ready_days: 1\n  pairing: warn\n  actor: warn")
	if err := os.MkdirAll(filepath.Join(store, "spaces", "W-0099", "W-0100"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().AddDate(0, 0, -3).Format(time.RFC3339)
	p := filepath.Join(store, "items", "W-0001.yaml")
	body := readFile(t, p)
	writeFile(t, p, strings.Replace(body, "updated_at:", "updated_at: "+old+" #", 1))

	r := mustRun(t, store, "check")
	for _, want := range []string{"W-0001: stale: ready", "orphan space", "W-0099", "nested space", "W-0001: open item has no space", "W-0001: 1 events in events.jsonl have no actor"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("check output missing %q:\n%s", want, r.stdout)
		}
	}
	s := mustFail(t, store, "check", "--strict")
	if !strings.Contains(s.stderr, "work check: 5 errors") || strings.Count(s.stdout, "warning: ") != 5 {
		t.Fatalf("strict should list each warning and fail:\n%s\n%s", s.stdout, s.stderr)
	}
	// unset pairing and a store without spaces/: no pairing warning
	bare := newStore(t)
	mustRun(t, bare, "new", "x")
	if r := mustRun(t, bare, "check", "--strict"); strings.Contains(r.stdout, "space") {
		t.Fatalf("unexpected pairing warning: %q", r.stdout)
	}
}

func TestBoardFreshnessAndAtomicConcurrentWrites(t *testing.T) {
	t.Setenv("WORK_ACTOR", "w")
	store := newStore(t)
	mustRun(t, store, "new", "a")
	if r := mustRun(t, store, "check"); strings.Contains(r.stdout, "board") {
		t.Fatalf("no board, no auto: %q", r.stdout)
	}
	mustRun(t, store, "board")
	mustRun(t, store, "board", "--check")
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(store, "board.html"), past, past); err != nil {
		t.Fatal(err)
	}
	mustRun(t, store, "set", "W-0001", "next=z")
	if r := mustRun(t, store, "check"); !strings.Contains(r.stdout, "warning: ") || !strings.Contains(r.stdout, "board.html is older than") {
		t.Fatalf("stale board not reported: %q", r.stdout)
	}
	mustFail(t, store, "check", "--strict")
	if r := run(t, store, "board", "--check"); r.code == 0 {
		t.Fatal("board --check should fail when stale")
	}
	mustRun(t, store, "board")
	mustRun(t, store, "check", "--strict")

	appendConfig(t, store, "board:\n  auto: true")
	const writers = 6
	results := make(chan result, writers)
	var wg sync.WaitGroup
	for i := range writers {
		wg.Go(func() { results <- run(t, store, "new", fmt.Sprintf("concurrent item %d", i)) })
	}
	writesDone := make(chan struct{})
	go func() {
		wg.Wait()
		close(results)
		close(writesDone)
	}()
	var incomplete bool
readBoard:
	for {
		html, err := os.ReadFile(filepath.Join(store, "board.html"))
		if err != nil || !strings.HasSuffix(strings.TrimSpace(string(html)), "</html>") {
			incomplete = true
		}
		select {
		case <-writesDone:
			break readBoard
		case <-time.After(time.Millisecond):
		}
	}
	if incomplete {
		t.Fatal("reader saw a missing or partial board during concurrent writes")
	}
	for r := range results {
		if r.code != 0 || r.stderr != "" {
			t.Fatalf("concurrent write failed: code=%d stderr=%q", r.code, r.stderr)
		}
	}
	html := readFile(t, filepath.Join(store, "board.html"))
	if !strings.HasSuffix(strings.TrimSpace(html), "</html>") {
		t.Fatalf("board incomplete or stale after concurrent writes (%d bytes)", len(html))
	}
	for i := range writers {
		if !strings.Contains(html, fmt.Sprintf("concurrent item %d", i)) {
			t.Fatalf("board is missing concurrent item %d", i)
		}
	}
	matches, _ := filepath.Glob(filepath.Join(store, ".board.html.*.tmp"))
	if len(matches) != 0 {
		t.Fatalf("temp files left: %v", matches)
	}
	os.Remove(filepath.Join(store, "board.html"))
	if r := mustRun(t, store, "check"); !strings.Contains(r.stdout, "does not exist") {
		t.Fatalf("missing board with auto not reported: %q", r.stdout)
	}
}

func TestBoardFreshnessDetectsHandEditsAndEventWrites(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "Original title")
	mustRun(t, store, "board")
	item := filepath.Join(store, "items", "W-0001.yaml")
	events := filepath.Join(store, "events.jsonl")
	board := filepath.Join(store, "board.html")
	touch := func(path string, at time.Time) {
		t.Helper()
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}

	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	touch(item, base)
	touch(events, base)
	touch(board, base.Add(100*time.Millisecond))
	mustRun(t, store, "board", "--check")
	body := readFile(t, item)
	writeFile(t, item, strings.Replace(body, "Original title", "Edited title", 1))
	touch(item, base.Add(200*time.Millisecond))
	if r := mustRun(t, store, "check"); !strings.Contains(r.stdout, "older than W-0001") {
		t.Fatalf("hand edit did not make board stale: %q", r.stdout)
	}
	mustFail(t, store, "board", "--check")
	mustRun(t, store, "board")
	if !strings.Contains(readFile(t, board), "Edited title") {
		t.Fatal("board did not pick up the hand edit")
	}
	mustRun(t, store, "board", "--check")
	touch(board, base.Add(300*time.Millisecond))
	touch(events, base.Add(400*time.Millisecond))
	if r := mustRun(t, store, "check"); !strings.Contains(r.stdout, "older than events.jsonl") {
		t.Fatalf("a newer event log did not make board stale: %q", r.stdout)
	}
}
