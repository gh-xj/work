package workcli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runStdin is run with stdin fed from input, for --batch.
func runStdin(t *testing.T, store, input string, args ...string) result {
	t.Helper()
	var out, errb bytes.Buffer
	full := append([]string{"--store", store}, args...)
	code := execWritersIn(full, strings.NewReader(input), &out, &errb)
	return result{code: code, stdout: out.String(), stderr: errb.String()}
}

func TestBatchNewSequentialContinueOnError(t *testing.T) {
	store := newStore(t)
	input := strings.Join([]string{
		`{"title":"First","priority":"P1","labels":["api","a,b"],"next":"write tests"}`,
		``,
		`{"title": broken}`,
		`{"title":"Nope","bogus":"x"}`,
		`{"priority":"P2"}`,
		`{"title":"Child","parent":"W-0001","fields":{"area":"cli"}}`,
	}, "\n") + "\n"
	r := runStdin(t, store, input, "new", "--batch")
	if r.code != 1 {
		t.Fatalf("exit = %d, want 1\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	// The child on line 6 references the item line 1 created: operations
	// run in order, and the failures between them do not stop the batch.
	wantOut := "line 1: W-0001\nline 6: W-0002\nbatch new: 2 created, 3 failed\n"
	if r.stdout != wantOut {
		t.Fatalf("stdout = %q, want %q", r.stdout, wantOut)
	}
	for _, want := range []string{"line 3: error:", "line 4: error: unknown field bogus", "line 5: error: missing \"title\""} {
		if !strings.Contains(r.stderr, want) {
			t.Fatalf("stderr lacks %q:\n%s", want, r.stderr)
		}
	}
	it := showItem(t, store, "W-0001")
	if it["title"] != "First" || it["priority"] != "P1" || it["next"] != "write tests" {
		t.Fatalf("W-0001 = %v", it)
	}
	// A list entry containing a comma stays one entry.
	if labels, _ := it["labels"].([]any); len(labels) != 2 || labels[0] != "api" || labels[1] != "a,b" {
		t.Fatalf("labels = %v", it["labels"])
	}
	child := showItem(t, store, "W-0002")
	if child["parent"] != "W-0001" || child["area"] != "cli" {
		t.Fatalf("W-0002 = %v", child)
	}
	// Failed lines wrote nothing and consumed no ids.
	if _, err := os.Stat(filepath.Join(store, "items", "W-0003.yaml")); err == nil {
		t.Fatal("a failed line wrote an item")
	}
}

func TestBatchNewJSONSummary(t *testing.T) {
	store := newStore(t)
	input := "{\"title\":\"One\"}\n{\"title\":\"Two\",\"bogus\":1}\n{\"title\":\"Three\",\"priority\":2}\n"
	r := runStdin(t, store, input, "--json", "new", "--batch")
	if r.code != 1 || r.stderr != "" {
		t.Fatalf("exit = %d stderr = %q, want 1 and empty", r.code, r.stderr)
	}
	m := decode(t, r.stdout)
	if m["schema_version"] != "v2" || m["command"] != "new" || m["ok"] != false {
		t.Fatalf("envelope = %v", m)
	}
	if m["total"] != float64(3) || m["succeeded"] != float64(2) || m["failed"] != float64(1) {
		t.Fatalf("counts = %v", m)
	}
	results, _ := m["results"].([]any)
	if len(results) != 3 {
		t.Fatalf("results = %v", m["results"])
	}
	first := results[0].(map[string]any)
	second := results[1].(map[string]any)
	third := results[2].(map[string]any)
	if first["line"] != float64(1) || first["ok"] != true || first["id"] != "W-0001" {
		t.Fatalf("results[0] = %v", first)
	}
	if second["line"] != float64(2) || second["ok"] != false || !strings.Contains(second["error"].(string), "unknown field bogus") {
		t.Fatalf("results[1] = %v", second)
	}
	if third["id"] != "W-0002" {
		t.Fatalf("results[2] = %v", third)
	}
	// Numbers are stored as their JSON spelling.
	if got := showItem(t, store, "W-0002")["priority"]; got != "2" {
		t.Fatalf("priority = %v, want \"2\"", got)
	}
}

func TestBatchEmptyInput(t *testing.T) {
	store := newStore(t)
	r := runStdin(t, store, "\n  \n", "new", "--batch")
	if r.code != 0 || r.stdout != "batch new: 0 created, 0 failed\n" {
		t.Fatalf("empty batch: %+v", r)
	}
	r = runStdin(t, store, "", "--json", "set", "--batch")
	if r.code != 0 {
		t.Fatalf("empty set batch exit = %d", r.code)
	}
	m := decode(t, r.stdout)
	if m["ok"] != true || m["total"] != float64(0) {
		t.Fatalf("empty summary = %v", m)
	}
	if results, ok := m["results"].([]any); !ok || len(results) != 0 {
		t.Fatalf("results must be an empty array: %v", m["results"])
	}
}

func TestBatchSetFormsAndForce(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "One", "next=old")
	mustRun(t, store, "new", "Two")
	mustRun(t, store, "--actor", "alice", "claim", "W-0002")

	input := strings.Join([]string{
		`{"id":"W-0001","next":"review"}`, // top-level field
		`{"id":"W-0001","fields":{"priority":"P1"},"assign":["label+=cli"]}`,
		`{"id":"W-0002","next":"steal"}`,               // alice holds it
		`{"id":"W-0002","next":"forced","force":true}`, // per-line force
		`{"id":"W-0001","next":null}`,                  // null deletes
		`{"id":"W-9999","next":"ghost"}`,               // not found
	}, "\n") + "\n"
	r := runStdin(t, store, input, "--actor", "bob", "set", "--batch")
	if r.code != 1 {
		t.Fatalf("exit = %d\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	if !strings.HasSuffix(r.stdout, "batch set: 4 updated, 2 failed\n") {
		t.Fatalf("stdout = %q", r.stdout)
	}
	for _, want := range []string{"line 3: error:", "alice holds W-0002", "line 6: error:"} {
		if !strings.Contains(r.stderr, want) {
			t.Fatalf("stderr lacks %q:\n%s", want, r.stderr)
		}
	}
	one := showItem(t, store, "W-0001")
	if _, ok := one["next"]; ok {
		t.Fatalf("null did not delete next: %v", one)
	}
	if one["priority"] != "P1" {
		t.Fatalf("fields object not applied: %v", one)
	}
	if labels, _ := one["labels"].([]any); len(labels) != 1 || labels[0] != "cli" {
		t.Fatalf("assign not applied: %v", one["labels"])
	}
	if got := showItem(t, store, "W-0002")["next"]; got != "forced" {
		t.Fatalf("forced line left next = %v", got)
	}

	// --force on the command applies to every line.
	r = runStdin(t, store, "{\"id\":\"W-0002\",\"next\":\"again\"}\n", "--actor", "bob", "set", "--batch", "--force")
	if r.code != 0 || showItem(t, store, "W-0002")["next"] != "again" {
		t.Fatalf("batch --force: %+v", r)
	}
}

func TestBatchSetJSONSummary(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "One")
	r := runStdin(t, store, "{\"id\":\"W-0001\",\"assign\":{\"next\":\"via object\"}}\n", "--json", "set", "--batch")
	if r.code != 0 {
		t.Fatalf("exit = %d stderr = %s", r.code, r.stderr)
	}
	m := decode(t, r.stdout)
	if m["command"] != "set" || m["ok"] != true || m["succeeded"] != float64(1) {
		t.Fatalf("summary = %v", m)
	}
	results, _ := m["results"].([]any)
	if len(results) != 1 || results[0].(map[string]any)["id"] != "W-0001" {
		t.Fatalf("results = %v", m["results"])
	}
	if got := showItem(t, store, "W-0001")["next"]; got != "via object" {
		t.Fatalf("assign object left next = %v", got)
	}
}

func TestBatchRejectsBadShapes(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "Existing")
	input := strings.Join([]string{
		`["not","an","object"]`,
		`{"op":"set","title":"wrong batch"}`,
		`{"title":42}`,
		`{"title":"x","labels":[{}]}`,
		`{"title":"x","fields":"nope"}`,
		`{"title":"x","assign":"priority=P1"}`,
		`{"title":"x","force":true}`,
		`{"title":"x"} trailing`,
	}, "\n") + "\n"
	r := runStdin(t, store, input, "new", "--batch")
	if r.code != 1 || !strings.HasSuffix(r.stdout, "batch new: 0 created, 8 failed\n") {
		t.Fatalf("bad shapes: %+v", r)
	}
	for line := 1; line <= 8; line++ {
		if !strings.Contains(r.stderr, fmt.Sprintf("line %d: error:", line)) {
			t.Fatalf("stderr lacks a line %d error:\n%s", line, r.stderr)
		}
	}
	if got := mustRun(t, store, "ls", "-a", "--cols", "id").stdout; got != "W-0001\n" {
		t.Fatalf("bad lines created items: %q", got)
	}

	setInput := strings.Join([]string{
		`{"next":"no id"}`,
		`{"id":"W-0001"}`,
		`{"id":"W-0001","force":"yes","next":"x"}`,
		`{"id":7,"next":"x"}`,
	}, "\n") + "\n"
	r = runStdin(t, store, setInput, "set", "--batch")
	if r.code != 1 || !strings.HasSuffix(r.stdout, "batch set: 0 updated, 4 failed\n") {
		t.Fatalf("bad set shapes: %+v", r)
	}
	if _, ok := showItem(t, store, "W-0001")["next"]; ok {
		t.Fatal("a bad set line wrote")
	}
}

func TestBatchUsageErrors(t *testing.T) {
	store := newStore(t)
	for _, args := range [][]string{
		{"new", "--batch", "A title"},
		{"new"},
		{"set", "--batch", "W-0001"},
		{"set", "--batch", "W-0001", "next=x"},
		{"set"},
		{"set", "W-0001"},
	} {
		if r := runStdin(t, store, "", args...); r.code != 2 {
			t.Fatalf("work %s: exit = %d, want usage 2 (stdout %q stderr %q)",
				strings.Join(args, " "), r.code, r.stdout, r.stderr)
		}
	}
}

// batchTitle used to compare the top-level title and fields.title with
// !=, which panics on uncomparable types (slices, maps) once Values were
// decoded from JSON into any. It must now report a line error instead.
func TestBatchTitleConflict(t *testing.T) {
	store := newStore(t)
	input := strings.Join([]string{
		// Matching title at the top level and in fields is not a conflict.
		`{"title":"Same","fields":{"title":"Same"}}`,
		// A scalar mismatch is a reported conflict, not a panic.
		`{"title":"A","fields":{"title":"B"}}`,
		// A non-string (uncomparable) title in both places must not panic
		// the batch; it is a reported line error either way.
		`{"title":["a"],"fields":{"title":["b"]}}`,
		`{"title":["a"],"fields":{"title":["a"]}}`,
	}, "\n") + "\n"
	r := runStdin(t, store, input, "new", "--batch")
	if r.code != 1 {
		t.Fatalf("exit = %d, want 1 (no panic)\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	if !strings.HasSuffix(r.stdout, "batch new: 1 created, 3 failed\n") {
		t.Fatalf("stdout = %q", r.stdout)
	}
	for _, want := range []string{
		`line 2: error: conflicting "title" values at the top level and in fields`,
		`line 3: error:`,
		`line 4: error:`,
	} {
		if !strings.Contains(r.stderr, want) {
			t.Fatalf("stderr lacks %q:\n%s", want, r.stderr)
		}
	}
	if got := showItem(t, store, "W-0001")["title"]; got != "Same" {
		t.Fatalf("matching title = %v", got)
	}
}

// set --batch treats title like any other declared field when it arrives
// through fields rather than at the top level (title has no special
// handling in batchSet; batchTitle is new-only).
func TestBatchSetFieldsTitle(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "Old title")
	r := runStdin(t, store, `{"id":"W-0001","fields":{"title":"New title"}}`+"\n", "set", "--batch")
	if r.code != 0 {
		t.Fatalf("exit = %d\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	if got := showItem(t, store, "W-0001")["title"]; got != "New title" {
		t.Fatalf("title = %v, want \"New title\"", got)
	}
}

// checkBatchOp's op check must refuse a mismatch in both directions:
// op:"set" fed to new --batch is covered by TestBatchRejectsBadShapes;
// this covers op:"new" fed to set --batch.
func TestBatchOpMismatchBothDirections(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "Existing")
	r := runStdin(t, store, `{"op":"new","id":"W-0001","next":"x"}`+"\n", "set", "--batch")
	if r.code != 1 || !strings.HasSuffix(r.stdout, "batch set: 0 updated, 1 failed\n") {
		t.Fatalf("op mismatch into set --batch: %+v", r)
	}
	if !strings.Contains(r.stderr, `op "new" does not match set --batch`) {
		t.Fatalf("stderr = %q", r.stderr)
	}
	if _, ok := showItem(t, store, "W-0001")["next"]; ok {
		t.Fatal("mismatched op line still wrote")
	}
}

func TestBatchLongLineAndBoardAuto(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "config.yaml"), "version: 1\nboard:\n  auto: true\n")
	long := strings.Repeat("x", 70_000) // past bufio.Scanner's default limit
	input := `{"title":"Long","description":"` + long + `"}` + "\n" + `{"title":"Second"}` + "\n"
	r := runStdin(t, store, input, "new", "--batch")
	if r.code != 0 {
		t.Fatalf("long line batch: %+v", r)
	}
	if got := showItem(t, store, "W-0001")["description"]; got != long {
		t.Fatalf("description truncated: %v", got)
	}
	board := readFile(t, filepath.Join(store, "board.html"))
	if !strings.Contains(board, "Long") || !strings.Contains(board, "Second") {
		t.Fatal("board.auto did not refresh after the batch")
	}
}
