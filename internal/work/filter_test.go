package work

import (
	"testing"
	"time"
)

func TestCompareValues(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"9", "10", -1}, {"10", "9", 1}, {"2.5", "2.50", 0},
		{"2026-12-20", "2026-12-23", -1}, {"2027-01-01", "2026-12-31", 1},
		{"2026-12-20", "2026-12-20T00:00:00Z", 0},
		{"abc", "abd", -1},
	}
	for _, c := range cases {
		if got := CompareValues(c.a, c.b); got != c.want {
			t.Errorf("CompareValues(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestParseFilterOrdering(t *testing.T) {
	for _, s := range []string{"deadline<2026-12-23", "n>=3", "n<=3", "n>3", "n<3"} {
		f, err := ParseFilter(s)
		if err != nil || len(f.Values) != 1 {
			t.Errorf("%s: %v %v", s, f, err)
		}
		if f.String() != s {
			t.Errorf("String() = %q want %q", f.String(), s)
		}
	}
	if _, err := ParseFilter("n>"); err == nil {
		t.Error("n> accepted")
	}
	// a pipe is part of the value for ordering ops, not an alternation
	if f, _ := ParseFilter("n<a|b"); len(f.Values) != 1 {
		t.Errorf("values %v", f.Values)
	}
}

func TestDueState(t *testing.T) {
	now := time.Date(2026, 12, 16, 15, 30, 0, 0, time.UTC)
	cases := []struct {
		deadline        string
		days            int
		within, overdue bool
		ok              bool
	}{
		{"2026-12-15", 7, true, true, true},
		{"2026-12-16", 0, true, false, true}, // due today is not overdue
		{"2026-12-17", 0, false, false, true},
		{"2026-12-23", 7, true, false, true},
		{"2026-12-24", 7, false, false, true},
		{"2026-12-16T10:00:00Z", 0, true, true, true}, // a timestamp that has passed
		{"2026-12-16T18:00:00Z", 0, true, false, true},
		{"", 7, false, false, false},
		{"soon", 7, false, false, false},
	}
	for _, c := range cases {
		w, o, ok := DueState(c.deadline, now, c.days)
		if w != c.within || o != c.overdue || ok != c.ok {
			t.Errorf("DueState(%q,%d) = %v %v %v, want %v %v %v", c.deadline, c.days, w, o, ok, c.within, c.overdue, c.ok)
		}
	}
}
