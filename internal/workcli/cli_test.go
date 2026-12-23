package workcli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These tests drive the CLI end to end through execWriters against a store
// in a temp dir. They only read what the binary prints and writes.

type result struct {
	code   int
	stdout string
	stderr string
}

func run(t *testing.T, store string, args ...string) result {
	t.Helper()
	var out, errb bytes.Buffer
	full := append([]string{"--store", store}, args...)
	code := execWriters(full, &out, &errb)
	return result{code: code, stdout: out.String(), stderr: errb.String()}
}

func mustRun(t *testing.T, store string, args ...string) result {
	t.Helper()
	r := run(t, store, args...)
	if r.code != 0 {
		t.Fatalf("work %s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args, " "), r.code, r.stdout, r.stderr)
	}
	return r
}

func mustFail(t *testing.T, store string, args ...string) result {
	t.Helper()
	r := run(t, store, args...)
	if r.code == 0 {
		t.Fatalf("work %s: want non-zero exit, got 0\nstdout: %s", strings.Join(args, " "), r.stdout)
	}
	return r
}

func newStore(t *testing.T) string {
	t.Helper()
	store := filepath.Join(t.TempDir(), ".work")
	mustRun(t, store, "init")
	return store
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func decode(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, s)
	}
	return m
}

// showItem returns the item map from `show --json`.
func showItem(t *testing.T, store, id string) map[string]any {
	t.Helper()
	m := decode(t, mustRun(t, store, "--json", "show", id).stdout)
	item, ok := m["item"].(map[string]any)
	if !ok {
		t.Fatalf("show --json has no item object: %v", m)
	}
	return item
}

func TestInitNewSetShowRoundTrip(t *testing.T) {
	store := newStore(t)
	for _, p := range []string{"config.yaml", ".gitignore", "items"} {
		if _, err := os.Stat(filepath.Join(store, p)); err != nil {
			t.Fatalf("init did not create %s: %v", p, err)
		}
	}

	r := mustRun(t, store, "new", "First item", "priority=P1", "label=infra", "next=write tests")
	if got := strings.TrimSpace(r.stdout); got != "W-0001" {
		t.Fatalf("new printed %q, want W-0001", got)
	}
	mustRun(t, store, "set", "W-0001", "link+=https://example.test/1", "label+=cli", "next=")

	it := showItem(t, store, "W-0001")
	if it["title"] != "First item" || it["status"] != "ready" || it["priority"] != "P1" {
		t.Fatalf("unexpected item: %v", it)
	}
	if _, ok := it["next"]; ok {
		t.Fatalf("next= should delete the key: %v", it)
	}
	if labels, _ := it["labels"].([]any); len(labels) != 2 || labels[0] != "infra" || labels[1] != "cli" {
		t.Fatalf("labels = %v", it["labels"])
	}
	if links, _ := it["links"].([]any); len(links) != 1 {
		t.Fatalf("links = %v", it["links"])
	}
	for _, k := range []string{"schema_version", "id", "created_at", "updated_at"} {
		if _, ok := it[k]; !ok {
			t.Fatalf("item lacks managed key %s: %v", k, it)
		}
	}

	mustRun(t, store, "set", "W-0001", "label-=infra")
	if labels, _ := showItem(t, store, "W-0001")["labels"].([]any); len(labels) != 1 || labels[0] != "cli" {
		t.Fatalf("label-= left %v", labels)
	}

	// Plain show prints the file as it is.
	plain := mustRun(t, store, "show", "W-0001").stdout
	if plain != readFile(t, filepath.Join(store, "items", "W-0001.yaml")) {
		t.Fatalf("show differs from the file:\n%s", plain)
	}

	// Second item gets the next id; parent must exist.
	mustRun(t, store, "new", "Child", "parent=W-0001")
	mustFail(t, store, "new", "Orphan", "parent=W-0099")
}

func TestManagedFieldRejected(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "x")
	r := mustFail(t, store, "set", "W-0001", "created_at=2020-01-01T00:00:00Z")
	if !strings.Contains(r.stderr, "written by work") {
		t.Fatalf("stderr = %q", r.stderr)
	}
}

func TestLosslessEditOfHandWrittenFile(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "config.yaml"), `version: 1
fields:
  epic:
    type: enum
    values: [api, web]
`)
	original := `schema_version: 1
id: W-0001
title: Hand written
status: active
# who holds it
claimant: alice # inline comment
custom_field: keep me
nested:
    a: 1
    b: [x, y]
links:
- one
- two
created_at: 2026-10-28T09:34:29.464358Z
updated_at: 2026-10-28T09:34:29.464358Z
`
	path := filepath.Join(store, "items", "W-0001.yaml")
	writeFile(t, path, original)

	mustRun(t, store, "--actor", "alice", "set", "W-0001", "next=ship it", "epic=api", "link+=three")
	got := readFile(t, path)

	// Every untouched original line survives, in order.
	gotLines := strings.Split(got, "\n")
	j := 0
	for _, line := range strings.Split(strings.TrimSuffix(original, "\n"), "\n") {
		if strings.HasPrefix(line, "updated_at:") || line == "- two" {
			continue
		}
		for j < len(gotLines) && gotLines[j] != line {
			j++
		}
		if j == len(gotLines) {
			t.Fatalf("line %q lost or reordered:\n%s", line, got)
		}
	}
	for _, want := range []string{"next: ship it", "epic: api", "- three", "updated_by: alice"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "updated_at: 2026-10-28T09:34:29.464358Z") {
		t.Fatalf("updated_at not refreshed:\n%s", got)
	}

	// Enum values are checked.
	mustFail(t, store, "--actor", "alice", "set", "W-0001", "epic=mobile")
}

func TestUnknownFieldRejected(t *testing.T) {
	store := newStore(t)
	r := mustFail(t, store, "new", "x", "bogus=1")
	if !strings.Contains(r.stderr, "unknown field bogus") {
		t.Fatalf("stderr = %q", r.stderr)
	}
	if _, err := os.Stat(filepath.Join(store, "items", "W-0001.yaml")); err == nil {
		t.Fatal("rejected new still wrote a file")
	}
	mustRun(t, store, "new", "x")
	mustFail(t, store, "set", "W-0001", "bogus=1")
	mustFail(t, store, "set", "W-0001", "next+=x") // not a list
	mustFail(t, store, "set", "W-0001", "not an assignment")
}

func TestClaimBlocksOthersUnlessForced(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "Shared")

	mustFail(t, store, "claim", "W-0001") // no actor
	mustRun(t, store, "--actor", "alice", "claim", "W-0001", "--for", "2d")
	it := showItem(t, store, "W-0001")
	if it["claimant"] != "alice" || it["status"] != "active" || it["claim_until"] == nil {
		t.Fatalf("after claim: %v", it)
	}

	r := mustFail(t, store, "--actor", "bob", "set", "W-0001", "next=steal")
	if !strings.Contains(r.stderr, "alice holds W-0001") {
		t.Fatalf("stderr = %q", r.stderr)
	}
	mustFail(t, store, "--actor", "bob", "claim", "W-0001")
	mustFail(t, store, "--actor", "bob", "release", "W-0001")

	mustRun(t, store, "--actor", "bob", "set", "W-0001", "next=forced", "--force")
	if it := showItem(t, store, "W-0001"); it["next"] != "forced" || it["updated_by"] != "bob" {
		t.Fatalf("forced write: %v", it)
	}

	// WORK_ACTOR is the same as --actor.
	t.Setenv("WORK_ACTOR", "alice")
	mustRun(t, store, "set", "W-0001", "next=mine")

	// An expired claim no longer blocks.
	mustRun(t, store, "set", "W-0001", "claim_until=2000-01-01T00:00:00Z")
	t.Setenv("WORK_ACTOR", "")
	mustRun(t, store, "--actor", "bob", "set", "W-0001", "next=after expiry")

	mustRun(t, store, "--actor", "bob", "claim", "W-0001")
	mustRun(t, store, "--actor", "bob", "release", "W-0001")
	if it := showItem(t, store, "W-0001"); it["claimant"] != nil || it["claim_until"] != nil || it["status"] != "ready" {
		t.Fatalf("release left a claim or did not restore ready: %v", it)
	}
	mustFail(t, store, "--actor", "bob", "release", "W-0001") // not claimed
}

func TestDoneOnCancelledRejected(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "Dropped")
	mustRun(t, store, "set", "W-0001", "status=cancelled")
	r := mustFail(t, store, "done", "W-0001", "too", "late")
	if !strings.Contains(r.stderr, "cancelled") {
		t.Fatalf("stderr = %q", r.stderr)
	}
	mustFail(t, store, "set", "W-0001", "status=finished")

	mustRun(t, store, "set", "W-0001", "status=active")
	mustRun(t, store, "done", "W-0001", "shipped", "v1")
	it := showItem(t, store, "W-0001")
	if it["status"] != "done" || it["result"] != "shipped v1" || it["completed_at"] == nil {
		t.Fatalf("after done: %v", it)
	}
	// Reopening clears completed_at.
	mustRun(t, store, "set", "W-0001", "status=active")
	if it := showItem(t, store, "W-0001"); it["completed_at"] != nil {
		t.Fatalf("reopen kept completed_at: %v", it)
	}
}

func TestAskAnswerFlow(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "Needs a decision")
	mustRun(t, store, "--actor", "agent", "claim", "W-0001")
	mustRun(t, store, "--actor", "agent", "ask", "W-0001", "Merge now?", "--to", "owner", "--options", "merge | wait")

	it := showItem(t, store, "W-0001")
	if it["status"] != "blocked" || it["blocked_on"] != "owner" || it["ask"] != "Merge now?" || it["blocked_since"] == nil {
		t.Fatalf("after ask: %v", it)
	}
	if opts, _ := it["ask_options"].([]any); len(opts) != 2 || opts[0] != "merge" || opts[1] != "wait" {
		t.Fatalf("ask_options = %v", it["ask_options"])
	}
	if got := mustRun(t, store, "ls", "-w", "blocked_on=owner", "--cols", "id").stdout; strings.TrimSpace(got) != "W-0001" {
		t.Fatalf("ls blocked_on=owner = %q", got)
	}

	// The person asked answers even though agent holds the claim.
	mustRun(t, store, "--actor", "owner", "answer", "W-0001", "1")
	it = showItem(t, store, "W-0001")
	if it["status"] != "active" {
		t.Fatalf("answer did not unblock: %v", it)
	}
	for _, k := range []string{"blocked_on", "blocked_since", "ask", "ask_options"} {
		if _, ok := it[k]; ok {
			t.Fatalf("answer left %s: %v", k, it)
		}
	}
	answers, _ := it["answers"].([]any)
	if len(answers) != 1 {
		t.Fatalf("answers = %v", it["answers"])
	}
	a := answers[0].(map[string]any)
	if a["answer"] != "merge" || a["ask"] != "Merge now?" || a["by"] != "owner" || a["at"] == nil {
		t.Fatalf("answer entry = %v", a)
	}

	mustFail(t, store, "answer", "W-0001", "again") // nothing open
	mustRun(t, store, "--actor", "agent", "ask", "W-0001", "Which region?")
	mustRun(t, store, "answer", "W-0001", "both", "regions")
	answers, _ = showItem(t, store, "W-0001")["answers"].([]any)
	if len(answers) != 2 || answers[1].(map[string]any)["answer"] != "both regions" {
		t.Fatalf("second answer = %v", answers)
	}
}

func TestCheckExitCode(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "Fine")
	if r := mustRun(t, store, "check"); !strings.Contains(r.stdout, "work check: ok") {
		t.Fatalf("check stdout = %q", r.stdout)
	}

	// Unparseable file.
	writeFile(t, filepath.Join(store, "items", "W-0002.yaml"), "title: [unclosed\n")
	r := mustFail(t, store, "check")
	if r.code != 1 || !strings.HasPrefix(r.stdout, "error: ") {
		t.Fatalf("check on broken yaml: exit %d stdout %q", r.code, r.stdout)
	}
	r = mustFail(t, store, "--json", "check")
	if !strings.Contains(r.stdout, `"path": "`+filepath.Join(store, "items", "W-0002.yaml")) {
		t.Fatalf("check --json does not name the broken file: %s", r.stdout)
	}
	// Other commands still list the good items and report the bad one.
	ls := run(t, store, "ls", "--cols", "id")
	if ls.code != 1 || strings.TrimSpace(ls.stdout) != "W-0001" || !strings.Contains(ls.stderr, "W-0002.yaml") {
		t.Fatalf("ls with a bad file: %+v", ls)
	}

	// Parseable but invalid: bad status, missing title, id mismatch.
	writeFile(t, filepath.Join(store, "items", "W-0002.yaml"), "id: W-0003\nstatus: doing\n")
	r = mustFail(t, store, "--json", "check")
	m := decode(t, r.stdout)
	if m["ok"] != false {
		t.Fatalf("check --json ok = %v", m["ok"])
	}
	problems, _ := m["problems"].([]any)
	text := ""
	for _, p := range problems {
		text += p.(map[string]any)["message"].(string) + "\n"
	}
	for _, want := range []string{"status", "title is required", "does not match the file name"} {
		if !strings.Contains(text, want) {
			t.Fatalf("problems lack %q:\n%s", want, text)
		}
	}
}

func TestCheckPlainNamesBrokenFile(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "items", "W-0002.yaml"), "title: [unclosed\n")
	if r := mustFail(t, store, "check"); !strings.Contains(r.stdout, "W-0002.yaml") {
		t.Fatalf("check stdout = %q", r.stdout)
	}
}

func TestCheckRulesAndExpiredClaimWarning(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "config.yaml"), `version: 1
rules:
  - when: [blocked_on=owner]
    require: [ask!=]
    message: an item waiting on the owner needs an ask
`)
	// set refuses a write that breaks a rule.
	mustRun(t, store, "new", "x")
	r := mustFail(t, store, "set", "W-0001", "blocked_on=owner")
	if !strings.Contains(r.stderr, "needs an ask") {
		t.Fatalf("stderr = %q", r.stderr)
	}
	// A hand edit that breaks it is caught by check.
	path := filepath.Join(store, "items", "W-0001.yaml")
	writeFile(t, path, readFile(t, path)+"blocked_on: owner\n")
	mustFail(t, store, "check")
	mustRun(t, store, "set", "W-0001", "ask=Go?")
	mustRun(t, store, "check")

	// Expired claims are warnings, not errors.
	mustRun(t, store, "new", "y", "claimant=bob", "claim_until=2000-01-01T00:00:00Z")
	r = mustRun(t, store, "check")
	if !strings.Contains(r.stdout, "warning:") || !strings.Contains(r.stdout, "expired") {
		t.Fatalf("check stdout = %q", r.stdout)
	}
}

func TestBadConfigRejected(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "config.yaml"), "version: 1\nfields:\n  epic:\n    type: enum\n")
	r := mustFail(t, store, "ls")
	if !strings.Contains(r.stderr, "enum field epic needs values") {
		t.Fatalf("stderr = %q", r.stderr)
	}
	writeFile(t, filepath.Join(store, "config.yaml"), "version: 1\nfields:\n  status:\n    type: enum\n    values: [todo]\n")
	mustFail(t, store, "ls")

	mustFail(t, filepath.Join(t.TempDir(), ".work"), "ls") // not initialized
}

func TestLsFromPrefixesIDs(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "Local")
	otherRoot := filepath.Join(t.TempDir(), "sibling-epic")
	other := filepath.Join(otherRoot, ".work")
	mustRun(t, other, "init")
	mustRun(t, other, "new", "Remote one")
	mustRun(t, other, "new", "Remote two")
	mustRun(t, other, "done", "W-0002")

	got := mustRun(t, store, "ls", "--cols", "id,title", "--from", "sib="+other).stdout
	want := "W-0001\tLocal\nsib:W-0001\tRemote one\n"
	if got != want {
		t.Fatalf("ls --from:\n%q\nwant\n%q", got, want)
	}

	// Without a name the directory holding .work names the store.
	got = mustRun(t, store, "ls", "-a", "--cols", "id", "--from", other).stdout
	want = "W-0001\nsibling-epic:W-0001\nsibling-epic:W-0002\n"
	if got != want {
		t.Fatalf("ls -a --from:\n%q\nwant\n%q", got, want)
	}

	m := decode(t, mustRun(t, store, "--json", "ls", "--from", "sib="+other, "-w", "title~remote").stdout)
	items, _ := m["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != "sib:W-0001" {
		t.Fatalf("ls --json --from items = %v", items)
	}

	// --from is read-only: the other store is untouched.
	before := readFile(t, filepath.Join(other, "items", "W-0001.yaml"))
	mustRun(t, store, "ls", "--from", other)
	if readFile(t, filepath.Join(other, "items", "W-0001.yaml")) != before {
		t.Fatal("--from changed the other store")
	}
}

func TestLsFiltersAndViews(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "config.yaml"), `version: 1
views:
  p1: [priority=P1]
columns: [id, priority]
`)
	mustRun(t, store, "new", "a", "priority=P1")
	mustRun(t, store, "new", "b", "priority=P2")
	mustRun(t, store, "new", "c")
	mustRun(t, store, "set", "W-0003", "status=cancelled")

	if got := mustRun(t, store, "ls").stdout; got != "W-0001\tP1\nW-0002\tP2\n" {
		t.Fatalf("ls with config columns = %q", got)
	}
	if got := mustRun(t, store, "ls", "-w", "priority!=P1", "--cols", "id").stdout; got != "W-0002\n" {
		t.Fatalf("ls priority!=P1 = %q", got)
	}
	if got := mustRun(t, store, "ls", "-a", "-w", "priority=", "--cols", "id").stdout; got != "W-0003\n" {
		t.Fatalf("ls -a priority= = %q", got)
	}
	if got := mustRun(t, store, "view", "p1", "--cols", "id").stdout; got != "W-0001\n" {
		t.Fatalf("view p1 = %q", got)
	}
	// A status view sees closed items.
	if got := mustRun(t, store, "view", "ready", "--cols", "id").stdout; got != "W-0001\nW-0002\n" {
		t.Fatalf("view ready = %q", got)
	}
	if got := mustRun(t, store, "view").stdout; !strings.Contains(got, "p1\tpriority=P1") || !strings.Contains(got, "blocked\tstatus=blocked") {
		t.Fatalf("view list = %q", got)
	}
	mustFail(t, store, "view", "nope")
	mustFail(t, store, "ls", "-w", "bad filter")
}

func TestJSONShapes(t *testing.T) {
	store := newStore(t)

	m := decode(t, mustRun(t, store, "--json", "new", "Shape", "priority=P2").stdout)
	if m["schema_version"] != "v2" || m["store"] != store {
		t.Fatalf("new --json envelope = %v", m)
	}
	item := m["item"].(map[string]any)
	if item["id"] != "W-0001" || item["schema_version"] != float64(1) {
		t.Fatalf("new --json item = %v", item)
	}

	for _, args := range [][]string{
		{"set", "W-0001", "next=x"},
		{"--actor", "a", "claim", "W-0001"},
		{"--actor", "a", "release", "W-0001"},
		{"ask", "W-0001", "q?"},
		{"answer", "W-0001", "yes"},
		{"done", "W-0001", "ok"},
		{"show", "W-0001"},
	} {
		m := decode(t, mustRun(t, store, append([]string{"--json"}, args...)...).stdout)
		if m["schema_version"] != "v2" {
			t.Fatalf("%v: schema_version = %v", args, m["schema_version"])
		}
		if it, ok := m["item"].(map[string]any); !ok || it["id"] != "W-0001" {
			t.Fatalf("%v: item = %v", args, m["item"])
		}
	}

	m = decode(t, mustRun(t, store, "--json", "ls", "-a").stdout)
	if items, ok := m["items"].([]any); !ok || len(items) != 1 {
		t.Fatalf("ls --json = %v", m)
	}
	m = decode(t, mustRun(t, store, "--json", "ls").stdout)
	if items, ok := m["items"].([]any); !ok || len(items) != 0 {
		t.Fatalf("ls --json with nothing open must be an empty array: %v", m)
	}

	m = decode(t, mustRun(t, store, "--json", "check").stdout)
	if m["ok"] != true {
		t.Fatalf("check --json = %v", m)
	}

	m = decode(t, mustRun(t, store, "--json", "brief", "W-0001").stdout)
	if m["id"] != "W-0001" || !strings.Contains(m["brief"].(string), "# W-0001 Shape") {
		t.Fatalf("brief --json = %v", m)
	}

	m = decode(t, mustRun(t, store, "--json", "migrate", "--dry-run").stdout)
	mig, _ := m["migration"].(map[string]any)
	if mig["dry_run"] != true {
		t.Fatalf("migrate --json = %v", m)
	}
	if _, ok := mig["changes"].([]any); !ok {
		t.Fatalf("migrate changes must be an array: %v", mig)
	}

	m = decode(t, mustRun(t, store, "--json", "version").stdout)
	if m["name"] != "work" || m["version"] == nil {
		t.Fatalf("version --json = %v", m)
	}
}

func TestBriefIncludesParentAndChildren(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "Epic", "description=The big picture.")
	mustRun(t, store, "new", "Task", "parent=W-0001", "next=do it", "link+=https://example.test/x")
	mustRun(t, store, "new", "Sibling", "parent=W-0001")

	got := mustRun(t, store, "brief", "W-0002").stdout
	for _, want := range []string{"# W-0002 Task", "Next: do it", "## Context", "W-0001 Epic", "The big picture.", "## Links", "## Item file"} {
		if !strings.Contains(got, want) {
			t.Fatalf("brief lacks %q:\n%s", want, got)
		}
	}
	got = mustRun(t, store, "brief", "W-0001").stdout
	if !strings.Contains(got, "## Open children") || !strings.Contains(got, "W-0003 Sibling") {
		t.Fatalf("parent brief lacks children:\n%s", got)
	}
}

func TestBoardWritesFile(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "On the board")
	out := filepath.Join(t.TempDir(), "board.html")
	if got := strings.TrimSpace(mustRun(t, store, "board", "-o", out).stdout); got != out {
		t.Fatalf("board printed %q", got)
	}
	if !strings.HasPrefix(readFile(t, out), "<!doctype html>") {
		t.Fatal("board is not HTML")
	}
	mustRun(t, store, "board")
	if _, err := os.Stat(filepath.Join(store, "board.html")); err != nil {
		t.Fatalf("default board path: %v", err)
	}
}

func TestBoardJSONReportsBadFiles(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "items", "W-0001.yaml"), "title: [unclosed\n")
	mustFail(t, store, "--json", "board", "-o", filepath.Join(t.TempDir(), "b.html"))
}

func TestMigrateOldStore(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "config.yaml"), "version: 1\ncounters:\n  W: 3\ncreated_at: 2026-01-01T00:00:00Z\n")
	writeFile(t, filepath.Join(store, "items", "W-0001.yaml"), "id: W-0001\ntitle: Old\nstatus: ready\n")
	writeFile(t, filepath.Join(store, "inbox", "IN-0001.yaml"), "id: IN-0001\ntitle: Captured\nstatus: open\nbody: raw note\n")
	writeFile(t, filepath.Join(store, "inbox", "IN-0002.yaml"), "id: IN-0002\ntitle: Gone\nstatus: accepted\n")

	dry := mustRun(t, store, "migrate", "--dry-run").stdout
	if !strings.Contains(dry, "removed inbox/ (2 files)") || !strings.Contains(dry, "would change 5") {
		t.Fatalf("dry run = %q", dry)
	}
	if _, err := os.Stat(filepath.Join(store, "items", "W-0002.yaml")); err == nil {
		t.Fatal("dry run wrote an item")
	}

	if _, err := os.Stat(filepath.Join(store, "inbox")); err != nil {
		t.Fatal("dry run removed inbox/")
	}

	mustRun(t, store, "migrate")
	if _, err := os.Stat(filepath.Join(store, "inbox")); !os.IsNotExist(err) {
		t.Fatalf("inbox/ left after migrate: %v", err)
	}
	it := showItem(t, store, "W-0002")
	if it["title"] != "Captured" || it["source_inbox_id"] != "IN-0001" || it["description"] != "raw note" {
		t.Fatalf("migrated inbox item = %v", it)
	}
	if strings.Contains(readFile(t, filepath.Join(store, "config.yaml")), "counters") {
		t.Fatal("counters left in config.yaml")
	}
	// Idempotent.
	if got := mustRun(t, store, "migrate").stdout; !strings.Contains(got, "changed 0") {
		t.Fatalf("second migrate = %q", got)
	}
}

func TestUsageErrorExitCode(t *testing.T) {
	store := newStore(t)
	if r := run(t, store, "no-such-command"); r.code != 2 {
		t.Fatalf("unknown command exit = %d", r.code)
	}
	if r := run(t, store, "--actor", "a", "claim", "W-0001"); r.code != 1 {
		t.Fatalf("missing item exit = %d", r.code)
	}
	if r := run(t, store, "show", "nope"); r.code != 1 || !strings.Contains(r.stderr, "bad id") {
		t.Fatalf("bad id: %+v", r)
	}
}

func TestClaimDefaultsToFourHours(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "Default ttl")
	mustRun(t, store, "new", "No expiry")
	mustRun(t, store, "new", "Bad ttl")

	before := time.Now()
	r := mustRun(t, store, "--actor", "alice", "claim", "W-0001")
	if r.stderr != "" {
		t.Fatalf("first claim warned: %q", r.stderr)
	}
	it := showItem(t, store, "W-0001")
	until, err := time.Parse(time.RFC3339, it["claim_until"].(string))
	if err != nil {
		t.Fatalf("claim_until = %v: %v", it["claim_until"], err)
	}
	if d := until.Sub(before); d < 4*time.Hour-time.Minute || d > 4*time.Hour+time.Minute {
		t.Fatalf("default claim_until is %s after the claim, want about 4h", d)
	}
	if it["status"] != "active" || it["pre_claim_status"] != "ready" {
		t.Fatalf("after claim: %v", it)
	}

	// --for 0 is the explicit no-expiry claim.
	mustRun(t, store, "--actor", "alice", "claim", "W-0002", "--for", "0")
	if it := showItem(t, store, "W-0002"); it["claimant"] != "alice" || it["claim_until"] != nil {
		t.Fatalf("--for 0 claim: %v", it)
	}

	mustFail(t, store, "--actor", "alice", "claim", "W-0003", "--for", "-1h")
	mustFail(t, store, "--actor", "alice", "claim", "W-0003", "--for", "soon")

	// The help documents the default and the --for 0 escape hatch.
	help := run(t, store, "claim", "--help")
	if h := help.stdout + help.stderr; !strings.Contains(h, `--for="4h"`) || !strings.Contains(h, "never expires") {
		t.Fatalf("claim --help does not document --for 0:\n%s%s", help.stdout, help.stderr)
	}
}

func TestClaimRenewalWarnsAndReleaseRestores(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "Renew me")

	mustRun(t, store, "--actor", "alice", "claim", "W-0001")
	r := mustRun(t, store, "--actor", "alice", "claim", "W-0001")
	if !strings.Contains(r.stderr, "warning: alice already holds W-0001") ||
		!strings.Contains(r.stderr, "claim renewed until") {
		t.Fatalf("renewal stderr = %q", r.stderr)
	}
	if it := showItem(t, store, "W-0001"); it["status"] != "active" || it["pre_claim_status"] != "ready" {
		t.Fatalf("after renewal: %v", it)
	}

	// Renewing with --for 0 drops the expiry and says so.
	r = mustRun(t, store, "--actor", "alice", "claim", "W-0001", "--for", "0")
	if !strings.Contains(r.stderr, "already holds") || !strings.Contains(r.stderr, "no expiry") {
		t.Fatalf("renewal --for 0 stderr = %q", r.stderr)
	}
	if it := showItem(t, store, "W-0001"); it["claim_until"] != nil {
		t.Fatalf("renewal --for 0 left claim_until: %v", it)
	}

	// Release returns the item to ready, and the next claim is no renewal.
	mustRun(t, store, "--actor", "alice", "release", "W-0001")
	if it := showItem(t, store, "W-0001"); it["status"] != "ready" || it["pre_claim_status"] != nil {
		t.Fatalf("after release: %v", it)
	}
	if r := mustRun(t, store, "--actor", "bob", "claim", "W-0001"); r.stderr != "" {
		t.Fatalf("fresh claim warned: %q", r.stderr)
	}

	// Releasing while blocked on an ask keeps the item blocked.
	mustRun(t, store, "--actor", "bob", "ask", "W-0001", "Merge now?", "--to", "owner")
	mustRun(t, store, "--actor", "bob", "release", "W-0001")
	if it := showItem(t, store, "W-0001"); it["status"] != "blocked" || it["claimant"] != nil {
		t.Fatalf("release while blocked: %v", it)
	}
}

// An expired claim leaves the item active (not silently returned to ready,
// not silently hidden): it stays out of the ready view, but ls flags the
// stale claimant instead of looking like a live one, and anyone can take it
// over without --force.
func TestExpiredClaimStaysVisibleInLs(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "Stuck", "claimant=bob", "claim_until=2000-01-01T00:00:00Z")

	if it := showItem(t, store, "W-0001"); it["status"] != "ready" {
		t.Fatalf("new with claimant set: %v", it)
	}
	// Claim moves it to active with the expired claim recorded, same as a
	// claim that later expired.
	mustRun(t, store, "set", "W-0001", "status=active")

	r := mustRun(t, store, "ls")
	if !strings.Contains(r.stdout, "bob (expired)") {
		t.Fatalf("ls does not flag the expired claim: %q", r.stdout)
	}

	// The ready view does not resurrect it...
	r = mustRun(t, store, "view", "ready")
	if strings.Contains(r.stdout, "W-0001") {
		t.Fatalf("expired-claim item appeared in the ready view: %q", r.stdout)
	}
	// ...but it is not stuck: anyone can claim it without --force.
	if r := mustRun(t, store, "--actor", "carol", "claim", "W-0001"); r.stderr != "" {
		t.Fatalf("claim over expired claim warned: %q", r.stderr)
	}
	if it := showItem(t, store, "W-0001"); it["claimant"] != "carol" {
		t.Fatalf("takeover: %v", it)
	}

	// ls --json is unchanged by the flag: it reports the raw claim_until for
	// a caller to judge for itself.
	store2 := newStore(t)
	mustRun(t, store2, "new", "y", "claimant=bob", "claim_until=2000-01-01T00:00:00Z")
	rj := mustRun(t, store2, "--json", "ls")
	if strings.Contains(rj.stdout, "expired") {
		t.Fatalf("ls --json should not add the display marker: %q", rj.stdout)
	}
}

func TestSetIfMatchAndRev(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "x")
	rev := func() int {
		m := decode(t, mustRun(t, store, "--json", "show", "W-0001").stdout)["item"].(map[string]any)
		return int(m["rev"].(float64))
	}
	if rev() != 1 {
		t.Fatalf("rev after new = %d", rev())
	}
	mustRun(t, store, "set", "W-0001", "next=a", "--if-match", "1")
	if rev() != 2 {
		t.Fatalf("rev after set = %d", rev())
	}
	r := mustFail(t, store, "set", "W-0001", "next=b", "--if-match", "1")
	if r.code != 1 || !strings.Contains(r.stderr, "rev 2") {
		t.Errorf("exit %d stderr %q", r.code, r.stderr)
	}
	if got := decode(t, mustRun(t, store, "--json", "show", "W-0001").stdout)["item"].(map[string]any)["next"]; got != "a" {
		t.Errorf("refused write changed next to %v", got)
	}
	mustFail(t, store, "set", "W-0001", "rev=7")
	// batch: per-line if_match, a stale line fails and the rest run
	out := runStdin(t, store, `{"id":"W-0001","next":"c","if_match":2}
{"id":"W-0001","next":"d","if_match":2}
`, "set", "--batch")
	if out.code != 1 || !strings.Contains(out.stderr, "line 2") || !strings.Contains(out.stdout, "line 1: W-0001") {
		t.Errorf("batch if_match: %+v", out)
	}
}

func TestConcurrentCreatesGetDistinctIDs(t *testing.T) {
	store := newStore(t)
	const n = 12
	done := make(chan result, n)
	for i := 0; i < n; i++ {
		go func() { done <- run(t, store, "new", "parallel") }()
	}
	seen := map[string]bool{}
	for i := 0; i < n; i++ {
		r := <-done
		if r.code != 0 {
			t.Fatalf("new failed: %+v", r)
		}
		id := strings.TrimSpace(r.stdout)
		if seen[id] {
			t.Errorf("duplicate id %s", id)
		}
		seen[id] = true
	}
	mustRun(t, store, "check")
}

const stageConfig = `version: 2
fields:
  gate: {type: line}
board:
  group_by: stage
  columns: [id, stage]
  stages:
    - {name: waiting-on-you, when: ["blocked_on=owner"]}
    - {name: going, when: ["status=active"]}
`

func TestBoardStagesAreDisplayOnly(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "config.yaml"), stageConfig)
	mustRun(t, store, "new", "Active one", "status=active")
	mustRun(t, store, "new", "Idle one")
	before := readFile(t, filepath.Join(store, "items", "W-0001.yaml"))
	html := mustRun(t, store, "board", "-o", "-").stdout
	for _, want := range []string{"<h2>going (1)</h2>", "<h2>unmatched (1)</h2>", "<td>going</td>"} {
		if !strings.Contains(html, want) {
			t.Errorf("board lacks %q:\n%s", want, html)
		}
	}
	if readFile(t, filepath.Join(store, "items", "W-0001.yaml")) != before {
		t.Error("rendering the board changed an item file")
	}
	for _, args := range [][]string{{"--json", "ls"}, {"--json", "show", "W-0001"}} {
		if out := mustRun(t, store, args...).stdout; strings.Contains(out, "stage") {
			t.Errorf("%v exposes stage:\n%s", args, out)
		}
	}
	chk := mustRun(t, store, "check").stdout
	if !strings.Contains(chk, "warning:") || !strings.Contains(chk, "1 items match no stage") {
		t.Errorf("check = %q", chk)
	}
}

func TestStageConflictOnlyFailsCheckAndBoard(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "config.yaml"), "version: 2\nfields:\n  stage: {type: line}\nboard:\n  auto: true\n  stages:\n    - {name: a, when: []}\n")
	mustRun(t, store, "new", "one")
	out := mustRun(t, store, "--json", "ls").stdout
	if strings.Contains(out, `"stage"`) {
		t.Errorf("ls exposes stage: %s", out)
	}
	mustRun(t, store, "set", "W-0001", "status=active") // board.auto must not fail the write
	for _, cmd := range []string{"check", "board"} {
		r := mustFail(t, store, cmd)
		if !strings.Contains(r.stderr+r.stdout, "fields.stage") || !strings.Contains(r.stderr+r.stdout, "board.stages") {
			t.Errorf("%s error = %q %q", cmd, r.stdout, r.stderr)
		}
	}
}

func TestStageBadFilterOnlyFailsCheckAndBoard(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "config.yaml"), "version: 2\nboard:\n  stages:\n    - {name: oops, when: [\"???\"]}\n")
	mustRun(t, store, "ls")
	for _, cmd := range []string{"check", "board"} {
		r := mustFail(t, store, cmd)
		if !strings.Contains(r.stderr+r.stdout, "oops") {
			t.Errorf("%s output = %q %q", cmd, r.stdout, r.stderr)
		}
	}
}

func TestNewQuietAndTopLevelID(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	var o, e bytes.Buffer
	if code := execWriters([]string{"init"}, &o, &e); code != 0 {
		t.Fatalf("init: %d %s", code, e.String())
	}
	o.Reset()
	if code := execWriters([]string{"new", "--quiet", "one"}, &o, &e); code != 0 {
		t.Fatalf("new --quiet: %d %s", code, e.String())
	}
	if got := o.String(); got != "W-0001\n" {
		t.Fatalf("quiet output = %q", got)
	}
	o.Reset()
	if code := execWriters([]string{"new", "--quiet", "--json", "two"}, &o, &e); code != 0 || o.String() != "W-0002\n" {
		t.Fatalf("quiet --json: %d %q", code, o.String())
	}
	o.Reset()
	if code := execWriters([]string{"--json", "--fields=id", "new", "three"}, &o, &e); code != 0 {
		t.Fatalf("new --json: %d %s", code, e.String())
	}
	var got struct {
		ID   string
		Item struct{ ID string }
	}
	if err := json.Unmarshal(o.Bytes(), &got); err != nil || got.ID != "W-0003" || got.Item.ID != "W-0003" {
		t.Fatalf("json id: %v %+v", err, got)
	}
}

func TestGuessedVerbAliases(t *testing.T) {
	store := filepath.Join(t.TempDir(), ".work")
	for _, args := range [][]string{{"init"}, {"create", "a"}, {"finish", "W-0001", "ok"}, {"list", "--all"}} {
		var out, errOut bytes.Buffer
		if code := execWriters(append([]string{"--store", store}, args...), &out, &errOut); code != 0 {
			t.Fatalf("work %v: exit %d: %s", args, code, errOut.String())
		}
	}
}
