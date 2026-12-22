package work

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
)

// EventsFile is the append-only log of writes, next to config.yaml. One
// JSON object per line. Nothing reads it back to decide state (the item
// files are the truth); `work history` only prints it.
const EventsFile = "events.jsonl"

// Event is one line of the event log.
type Event struct {
	TS      string `json:"ts"`
	Actor   string `json:"actor,omitempty"`
	Op      string `json:"op"`
	ID      string `json:"id"`
	Summary string `json:"summary"`
}

func (s *Store) eventsPath() string { return filepath.Join(s.root, EventsFile) }

// quiet keys change on every write or follow another key; listing them in a
// summary would only repeat the news.
var quietKeys = map[string]bool{
	"updated_at": true, "updated_by": true, "rev": true, "completed_at": true,
	"blocked_since": true, "pre_claim_status": true, "schema_version": true,
}

// appendEvent adds one line to the log. Callers hold the store lock.
func (s *Store) appendEvent(ev Event) error {
	line, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(s.eventsPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// logWrite records that op changed it; before is its Map() from before the
// change (nil for a new item).
func (s *Store) logWrite(op string, it *Item, before map[string]any, actor string) error {
	summary := "created: " + clip(it.Get("title"))
	if before != nil {
		summary = summarize(before, it.Map())
	}
	if err := s.appendEvent(Event{TS: s.stamp(), Actor: actor, Op: op, ID: it.ID, Summary: summary}); err != nil {
		return fmt.Errorf("%s was written but the event log %s failed: %w", it.ID, EventsFile, err)
	}
	return nil
}

// summarize lists what differs between two item maps: key=value for an
// added key, key: old→new for a change, -key for a removal, and key +a -b
// for a list.
func summarize(before, after map[string]any) string {
	keys := map[string]bool{}
	for k := range before {
		keys[k] = true
	}
	for k := range after {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		if !quietKeys[k] {
			sorted = append(sorted, k)
		}
	}
	sort.Strings(sorted)
	var parts []string
	for _, k := range sorted {
		b, hadB := before[k]
		a, hasA := after[k]
		if hadB && hasA && reflect.DeepEqual(a, b) {
			continue
		}
		switch {
		case !hadB:
			parts = append(parts, k+"="+show(a))
		case !hasA:
			parts = append(parts, "-"+k)
		default:
			if la, ok := a.([]any); ok {
				if lb, ok := b.([]any); ok {
					parts = append(parts, k+" "+listDiff(lb, la))
					continue
				}
			}
			parts = append(parts, k+": "+show(b)+"→"+show(a))
		}
	}
	if len(parts) == 0 {
		return "no field changed"
	}
	return strings.Join(parts, "; ")
}

func listDiff(before, after []any) string {
	in := func(list []any, v any) bool {
		for _, x := range list {
			if reflect.DeepEqual(x, v) {
				return true
			}
		}
		return false
	}
	var out []string
	for _, v := range after {
		if !in(before, v) {
			out = append(out, "+"+show(v))
		}
	}
	for _, v := range before {
		if !in(after, v) {
			out = append(out, "-"+show(v))
		}
	}
	if len(out) == 0 {
		return "reordered"
	}
	return strings.Join(out, " ")
}

func show(v any) string {
	switch x := v.(type) {
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = show(e)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case map[string]any:
		return "{…}"
	}
	return clip(fmt.Sprint(v))
}

// clip flattens whitespace and shortens to 60 runes.
func clip(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 60 {
		return string(r[:59]) + "…"
	}
	return s
}

// History returns the logged events of id, oldest first. A line that does
// not parse is skipped: the log is append-only and may be hand-edited.
func (s *Store) History(id string) ([]Event, error) {
	f, err := os.Open(s.eventsPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 10<<20)
	for sc.Scan() {
		var ev Event
		if json.Unmarshal(sc.Bytes(), &ev) == nil && ev.ID == id {
			out = append(out, ev)
		}
	}
	return out, sc.Err()
}
