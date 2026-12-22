package work

import (
	"fmt"
	"regexp"
	"strings"
)

// Filter is one condition over an item's top-level key:
//
//	key=a|b    the value is a or b (for a list: holds a or b)
//	key=       the key is absent or empty
//	key!=a|b   the value is neither a nor b
//	key!=      the key is present and not empty
//	key~text   the value contains text, case ignored (for a list: any entry)
//	key<v key<=v key>v key>=v
//	           the value orders before/after v: numbers numerically, dates
//	           (YYYY-MM-DD) and timestamps chronologically, anything else as
//	           text. An absent key matches none of these.
type Filter struct {
	Key    string
	Op     string // "=", "!=", "~", "<", "<=", ">", ">="
	Values []string
}

var filterPattern = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_.-]*)(!=|<=|>=|=|<|>|~)(.*)$`)

// ParseFilter parses one condition.
func ParseFilter(s string) (Filter, error) {
	m := filterPattern.FindStringSubmatch(s)
	if m == nil {
		return Filter{}, fmt.Errorf("bad filter %q: use key=value, key!=value, key~text or key<value (also <=, >, >=)", s)
	}
	f := Filter{Key: m[1], Op: m[2]}
	if m[3] != "" {
		if f.Op == "~" || isOrdering(f.Op) {
			f.Values = []string{m[3]}
		} else {
			f.Values = strings.Split(m[3], "|")
		}
	}
	if isOrdering(f.Op) && len(f.Values) == 0 {
		return Filter{}, fmt.Errorf("bad filter %q: %s needs a value to compare with", s, f.Op)
	}
	return f, nil
}

func isOrdering(op string) bool { return op == "<" || op == "<=" || op == ">" || op == ">=" }

// ParseFilters parses a list of conditions, all of which must hold.
func ParseFilters(list []string) ([]Filter, error) {
	out := make([]Filter, 0, len(list))
	for _, s := range list {
		f, err := ParseFilter(s)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// Match reports whether the item satisfies f.
func (f Filter) Match(it *Item) bool {
	values := it.Doc.List(f.Key)
	switch f.Op {
	case "~":
		if len(f.Values) == 0 {
			return true
		}
		needle := strings.ToLower(f.Values[0])
		for _, v := range values {
			if strings.Contains(strings.ToLower(v), needle) {
				return true
			}
		}
		return false
	case "<", "<=", ">", ">=":
		for _, v := range values {
			c := CompareValues(v, f.Values[0])
			if (f.Op == "<" && c < 0) || (f.Op == "<=" && c <= 0) || (f.Op == ">" && c > 0) || (f.Op == ">=" && c >= 0) {
				return true
			}
		}
		return false
	case "=":
		if len(f.Values) == 0 {
			return len(values) == 0
		}
		return anyIn(values, f.Values)
	case "!=":
		if len(f.Values) == 0 {
			return len(values) > 0
		}
		return !anyIn(values, f.Values)
	}
	return false
}

func anyIn(have, want []string) bool {
	for _, h := range have {
		for _, w := range want {
			if h == w {
				return true
			}
		}
	}
	return false
}

// MatchAll reports whether the item satisfies every filter.
func MatchAll(it *Item, filters []Filter) bool {
	for _, f := range filters {
		if !f.Match(it) {
			return false
		}
	}
	return true
}

func (f Filter) String() string {
	return f.Key + f.Op + strings.Join(f.Values, "|")
}
