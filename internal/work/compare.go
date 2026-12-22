package work

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const dateLayout = "2006-01-02"

func validDate(v string) bool {
	_, err := time.Parse(dateLayout, v)
	return err == nil
}

func validNumber(v string) bool {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	return err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) && strings.TrimSpace(v) == v
}

// numberNode stores a number unquoted so YAML readers see a number.
func numberNode(v string) *yaml.Node {
	tag := "!!float"
	if _, err := strconv.ParseInt(v, 10, 64); err == nil {
		tag = "!!int"
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: v}
}

// parseWhen reads a date (YYYY-MM-DD) or an RFC 3339 time.
func parseWhen(v string) (time.Time, bool) {
	if t, err := time.Parse(dateLayout, v); err == nil {
		return t, true
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t, true
	}
	return time.Time{}, false
}

// CompareValues orders two scalar values: as numbers when both are numbers,
// as moments in time when both are dates or timestamps, otherwise as text.
// It returns -1, 0 or 1.
func CompareValues(a, b string) int {
	if fa, err := strconv.ParseFloat(a, 64); err == nil {
		if fb, err := strconv.ParseFloat(b, 64); err == nil {
			switch {
			case fa < fb:
				return -1
			case fa > fb:
				return 1
			}
			return 0
		}
	}
	if ta, ok := parseWhen(a); ok {
		if tb, ok := parseWhen(b); ok {
			switch {
			case ta.Before(tb):
				return -1
			case ta.After(tb):
				return 1
			}
			return 0
		}
	}
	return strings.Compare(a, b)
}

// SortKey is one --sort term: a key and a direction.
type SortKey struct {
	Key  string
	Desc bool
}

// ParseSort reads "deadline,priority:desc": comma separated keys, descending
// with a :desc suffix or a leading minus.
func ParseSort(spec string) ([]SortKey, error) {
	var out []SortKey
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k := SortKey{Key: part}
		switch {
		case strings.HasSuffix(part, ":desc"):
			k = SortKey{Key: strings.TrimSuffix(part, ":desc"), Desc: true}
		case strings.HasSuffix(part, ":asc"):
			k = SortKey{Key: strings.TrimSuffix(part, ":asc")}
		case strings.HasPrefix(part, "-"):
			k = SortKey{Key: part[1:], Desc: true}
		}
		if k.Key == "" {
			return nil, errBadSort(spec)
		}
		out = append(out, k)
	}
	return out, nil
}

type sortError string

func (e sortError) Error() string {
	return "bad --sort " + string(e) + `: use key,key:desc or key,-key (write --sort=-key for a leading minus)`
}

func errBadSort(spec string) error { return sortError(`"` + spec + `"`) }

// SortRows orders rows stably by keys; value returns a row's value of a
// key. A row without a value sorts last whatever the direction.
func SortRows[T any](rows []T, keys []SortKey, value func(row T, key string) string) {
	sort.SliceStable(rows, func(x, y int) bool {
		for _, k := range keys {
			a, b := value(rows[x], k.Key), value(rows[y], k.Key)
			switch {
			case a == "" && b == "":
				continue
			case a == "":
				return false
			case b == "":
				return true
			}
			c := CompareValues(a, b)
			if c == 0 {
				continue
			}
			if k.Desc {
				return c > 0
			}
			return c < 0
		}
		return false
	})
}

// DueState says whether deadline falls within days of now (overdue items
// included) and whether it is already past. A date (YYYY-MM-DD) is due on
// that calendar day in now's zone, so it is overdue from the next day on;
// a timestamp is overdue once it has passed. ok is false for a missing or
// unreadable deadline.
func DueState(deadline string, now time.Time, days int) (within, overdue, ok bool) {
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	horizon := today.AddDate(0, 0, days+1) // exclusive: the end of day today+days
	if t, err := time.Parse(dateLayout, deadline); err == nil {
		day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, now.Location())
		return day.Before(horizon), day.Before(today), true
	}
	if t, err := time.Parse(time.RFC3339, deadline); err == nil {
		return t.Before(horizon), t.Before(now), true
	}
	return false, false, false
}
