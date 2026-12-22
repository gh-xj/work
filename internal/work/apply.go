package work

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gopkg.in/yaml.v3"
)

var assignPattern = regexp.MustCompile(`(?s)^([A-Za-z_][A-Za-z0-9_]*)(\+=|-=|=)(.*)$`)

// Apply applies key=value, key+=value and key-=value assignments.
//
//	key=value    set a field; an empty value removes it
//	list=a,b     replace a list (comma separated)
//	list+=a      add one entry if missing
//	list-=a      remove one entry
//
// link and label stand for links and labels. Only declared fields (core or
// config.yaml) are accepted, so a typo fails instead of adding a key.
func Apply(it *Item, cfg Config, assigns []string) error {
	for _, a := range assigns {
		m := assignPattern.FindStringSubmatch(a)
		if m == nil {
			return fmt.Errorf("bad assignment %q: use key=value, key+=value or key-=value", a)
		}
		key, op, value := m[1], m[2], m[3]
		if alias, ok := listAliases[key]; ok {
			key = alias
		}
		if managedFields[key] {
			return fmt.Errorf("%s is written by work itself", key)
		}
		f, ok := cfg.Field(key)
		if !ok {
			return fmt.Errorf("unknown field %s: declare it under fields: in config.yaml (known: %s)", key, strings.Join(cfg.FieldNames(), ", "))
		}
		if f.Type == TypeList {
			list := it.Doc.List(key)
			switch op {
			case "+=":
				if !contains(list, value) {
					list = append(list, value)
				}
			case "-=":
				out := list[:0:0]
				for _, v := range list {
					if v != value {
						out = append(out, v)
					}
				}
				list = out
			default:
				list = nil
				for _, v := range strings.Split(value, ",") {
					if v = strings.TrimSpace(v); v != "" {
						list = append(list, v)
					}
				}
			}
			it.Doc.SetList(key, list)
			continue
		}
		if op != "=" {
			return fmt.Errorf("%s is not a list: use %s=value", key, key)
		}
		if value == "" {
			it.Doc.Delete(key)
			continue
		}
		if f.Type == TypeTime {
			t, err := ParseTime(value, time.Now())
			if err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
			it.Doc.SetStamp(key, Stamp(t))
			continue
		}
		switch f.Type {
		case TypeDate:
			if !validDate(value) {
				return fmt.Errorf("%s %q is not a date: use YYYY-MM-DD", key, value)
			}
			it.Doc.SetStamp(key, value)
			continue
		case TypeNumber:
			if !validNumber(value) {
				return fmt.Errorf("%s %q is not a number", key, value)
			}
			it.Doc.SetNode(key, numberNode(value))
			continue
		}
		it.Doc.Set(key, value)
	}
	return nil
}

// ParseTime reads an RFC 3339 time or a duration from now such as 4h or 2d.
func ParseTime(value string, now time.Time) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t, nil
	}
	d, err := ParseDuration(value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is neither an RFC 3339 time nor a duration like 4h or 2d", value)
	}
	return now.Add(d), nil
}

// ParseDuration accepts Go durations plus a d suffix for days.
func ParseDuration(value string) (time.Duration, error) {
	if strings.HasSuffix(value, "d") {
		var n int
		if _, err := fmt.Sscanf(value, "%dd", &n); err == nil && fmt.Sprintf("%dd", n) == value {
			return time.Duration(n) * 24 * time.Hour, nil
		}
	}
	return time.ParseDuration(value)
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Validate checks an item against the core fields, the declarations and the
// rules in config.yaml. exists reports whether an item id exists; nil skips
// the parent check. Keys nobody declared are left alone.
func Validate(it *Item, cfg Config, exists func(id string) bool) []error {
	var errs []error
	bad := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("%s: "+format, append([]any{it.ID}, args...)...))
	}
	if it.Doc.Get("id") != "" && it.Doc.Get("id") != it.ID {
		bad("id %s does not match the file name", it.Doc.Get("id"))
	}
	if v, err := strconv.Atoi(it.Doc.Get("schema_version")); err == nil && v > SchemaVersion {
		bad("schema_version %d is newer than this work supports (%d): upgrade work", v, SchemaVersion)
	}
	seen := map[string]bool{}
	for _, key := range append(it.Doc.Keys(), requiredKeys(cfg)...) {
		if seen[key] {
			continue
		}
		seen[key] = true
		f, ok := cfg.Field(key)
		if !ok {
			continue
		}
		n := it.Doc.Node(key)
		if !it.Doc.Has(key) {
			if f.Required {
				bad("%s is required", key)
			}
			continue
		}
		switch f.Type {
		case TypeList:
			for _, v := range it.Doc.List(key) {
				if strings.Contains(v, "\n") {
					bad("%s entries must be one line", key)
				}
			}
			continue
		}
		if n.Kind != yaml.ScalarNode {
			bad("%s must be a single value", key)
			continue
		}
		v := it.Doc.Get(key)
		switch f.Type {
		case TypeLine, TypeRef:
			if strings.Contains(v, "\n") {
				bad("%s must be one line", key)
			}
			if f.Required && strings.TrimSpace(v) == "" {
				bad("%s is required", key)
			}
			if f.Width > 0 && DisplayWidth(v) > f.Width {
				bad("%s %q is %d columns wide, more than %d (CJK counts 2)", key, v, DisplayWidth(v), f.Width)
			}
			if f.Pattern != "" && v != "" {
				if re, err := regexp.Compile(f.Pattern); err == nil && !re.MatchString(v) {
					bad("%s %q does not match %s", key, v, f.Pattern)
				}
			}
			if f.Type == TypeRef && exists != nil && v != "" && !exists(v) {
				bad("%s %s does not exist", key, v)
			}
		case TypeEnum:
			if !contains(f.Values, v) {
				bad("%s %q: one of %s", key, v, strings.Join(f.Values, ", "))
			}
		case TypeTime:
			if _, err := time.Parse(time.RFC3339, v); err != nil {
				bad("%s %q is not an RFC 3339 time", key, v)
			}
		case TypeDate:
			if !validDate(v) {
				bad("%s %q is not a date: use YYYY-MM-DD", key, v)
			}
		case TypeNumber:
			if !validNumber(v) {
				bad("%s %q is not a number", key, v)
			}
		}
	}
	for _, r := range cfg.Rules {
		if r.Warn() {
			continue
		}
		if msg, hit := r.violation(it); hit {
			bad("%s", msg)
		}
	}
	return errs
}

// RuleWarnings returns the violations of rules marked severity: warn. They
// never block a write; `work check` reports them as warnings.
func RuleWarnings(it *Item, cfg Config) []error {
	var out []error
	for _, r := range cfg.Rules {
		if !r.Warn() {
			continue
		}
		if msg, hit := r.violation(it); hit {
			out = append(out, fmt.Errorf("%s: %s", it.ID, msg))
		}
	}
	return out
}

func (r Rule) violation(it *Item) (string, bool) {
	when, _ := ParseFilters(r.When)
	req, _ := ParseFilters(r.Require)
	if !MatchAll(it, when) || MatchAll(it, req) {
		return "", false
	}
	if r.Message != "" {
		return r.Message, true
	}
	return fmt.Sprintf("when %s, needs %s", strings.Join(r.When, " "), strings.Join(r.Require, " ")), true
}

func requiredKeys(cfg Config) []string {
	var out []string
	for _, k := range cfg.FieldNames() {
		if f, _ := cfg.Field(k); f.Required {
			out = append(out, k)
		}
	}
	return out
}

// DisplayWidth counts terminal columns: Han, kana, Hangul, CJK punctuation
// and fullwidth forms take two, everything else one.
func DisplayWidth(s string) int {
	n := 0
	for _, r := range s {
		switch {
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul),
			r >= 0x3000 && r <= 0x303F, r >= 0xFF01 && r <= 0xFF60, r >= 0xFFE0 && r <= 0xFFE6:
			n += 2
		default:
			n++
		}
	}
	return n
}
