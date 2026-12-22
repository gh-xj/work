package workcli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const typedConfig = `version: 1
fields:
  deadline:
    type: date
  effort:
    type: number
  stage:
    type: enum
    values: [draft, review, shipped]
`

func typedStore(t *testing.T) string {
	t.Helper()
	store := newStore(t)
	writeFile(t, filepath.Join(store, "config.yaml"), typedConfig)
	mustRun(t, store, "new", "alpha", "deadline=2026-12-20", "effort=10", "stage=draft")
	mustRun(t, store, "new", "beta", "deadline=2027-01-05", "effort=9.5", "stage=review")
	mustRun(t, store, "new", "gamma", "deadline=2026-12-23", "effort=100")
	mustRun(t, store, "new", "delta") // no deadline, no effort
	return store
}

func ids(out string) []string {
	var got []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if l != "" {
			got = append(got, strings.Fields(l)[0])
		}
	}
	return got
}

func eq(a, b []string) bool { return strings.Join(a, ",") == strings.Join(b, ",") }

func TestTypedFieldsValidate(t *testing.T) {
	store := typedStore(t)
	for _, bad := range []string{"deadline=tomorrow", "deadline=2026-13-40", "effort=lots", "effort=1e999", "stage=nope"} {
		if r := mustFail(t, store, "set", "W-0001", bad); r.code != 1 {
			t.Errorf("%s: exit %d, want 1", bad, r.code)
		}
	}
	// stored unquoted so other YAML readers see a date and a number
	raw, _ := os.ReadFile(filepath.Join(store, "items", "W-0001.yaml"))
	if !strings.Contains(string(raw), "deadline: 2026-12-20\n") || !strings.Contains(string(raw), "effort: 10\n") {
		t.Errorf("date/number not written plainly:\n%s", raw)
	}
	// check catches hand-edited garbage
	p := filepath.Join(store, "items", "W-0002.yaml")
	b, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(b), "effort: 9.5", "effort: lots", 1)), 0o644)
	r := mustFail(t, store, "check")
	if !strings.Contains(r.stdout, "effort") || !strings.Contains(r.stdout, "not a number") {
		t.Errorf("check output: %s", r.stdout)
	}
}

func TestWhereComparisons(t *testing.T) {
	store := typedStore(t)
	cases := []struct {
		where string
		want  []string
	}{
		{"deadline<2026-12-23", []string{"W-0001"}},
		{"deadline<=2026-12-23", []string{"W-0001", "W-0003"}},
		{"deadline>2026-12-23", []string{"W-0002"}},
		{"deadline>=2026-12-23", []string{"W-0002", "W-0003"}},
		{"effort>9.9", []string{"W-0001", "W-0003"}}, // numeric, not "100" < "9.5" as text
		{"effort<10", []string{"W-0002"}},
		{"deadline!=2026-12-20", []string{"W-0002", "W-0003", "W-0004"}},
	}
	for _, c := range cases {
		got := ids(mustRun(t, store, "ls", "-w", c.where, "--cols", "id").stdout)
		if !eq(got, c.want) {
			t.Errorf("-w %s: got %v want %v", c.where, got, c.want)
		}
	}
	if r := mustFail(t, store, "ls", "-w", "deadline<"); r.code == 0 {
		t.Error("empty comparison value accepted")
	}
}

func TestSortAndLimit(t *testing.T) {
	store := typedStore(t)
	got := ids(mustRun(t, store, "ls", "--sort", "deadline", "--cols", "id").stdout)
	if want := []string{"W-0001", "W-0003", "W-0002", "W-0004"}; !eq(got, want) { // empty last
		t.Errorf("sort deadline: %v want %v", got, want)
	}
	got = ids(mustRun(t, store, "ls", "--sort=-deadline", "--cols", "id").stdout)
	if want := []string{"W-0002", "W-0003", "W-0001", "W-0004"}; !eq(got, want) {
		t.Errorf("sort -deadline: %v want %v", got, want)
	}
	got = ids(mustRun(t, store, "ls", "--sort=effort:desc", "--limit", "2", "--cols", "id").stdout)
	if want := []string{"W-0003", "W-0001"}; !eq(got, want) {
		t.Errorf("sort -effort limit 2: %v want %v", got, want)
	}
	got = ids(mustRun(t, store, "view", "all", "--sort", "effort", "--limit", "1", "--cols", "id").stdout)
	if want := []string{"W-0002"}; !eq(got, want) {
		t.Errorf("view sort/limit: %v want %v", got, want)
	}
	mustFail(t, store, "ls", "--limit", "-1")
}

// A store whose config only uses the v0.5.0 types keeps working.
func TestLegacyFieldsUnaffected(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "config.yaml"), "version: 1\nfields:\n  note:\n    type: line\n  due:\n    type: line\n")
	mustRun(t, store, "new", "x", "note=free text", "due=next week")
	mustRun(t, store, "check")
	got := ids(mustRun(t, store, "ls", "-w", "note~free", "--cols", "id").stdout)
	if !eq(got, []string{"W-0001"}) {
		t.Errorf("got %v", got)
	}
}
