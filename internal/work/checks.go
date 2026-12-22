package work

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// extraProblems are the config-gated and drift checks `work check` adds to
// the per-item ones. Everything here is a warning.
func (s *Store) extraProblems(cfg Config, items []*Item) []Problem {
	var out []Problem
	out = append(out, s.staleProblems(cfg, items)...)
	out = append(out, s.pairingProblems(cfg, items)...)
	out = append(out, s.actorProblems(cfg)...)
	out = append(out, s.boardProblems(cfg, items)...)
	return out
}

func (s *Store) staleProblems(cfg Config, items []*Item) []Problem {
	limits := map[string]int{
		"ready":   cfg.Check.StaleReadyDays,
		"active":  cfg.Check.StaleActiveDays,
		"blocked": cfg.Check.StaleBlockedDays,
	}
	now := s.now()
	var out []Problem
	for _, it := range items {
		days := limits[it.Status()]
		if days <= 0 {
			continue
		}
		t, ok := parseTime(it.Get("updated_at"))
		if !ok {
			continue
		}
		if age := int(now.Sub(t).Hours() / 24); age >= days {
			out = append(out, Problem{Path: it.Path, Warning: true,
				Message: fmt.Sprintf("%s: stale: %s for %d days (check.stale_%s_days: %d)", it.ID, it.Status(), age, it.Status(), days)})
		}
	}
	return out
}

// SpacesDir is where per-item space directories live (check.spaces_dir).
func (s *Store) SpacesDir(cfg Config) string {
	d := cfg.Check.SpacesDir
	if d == "" {
		d = "spaces"
	}
	if filepath.IsAbs(d) {
		return d
	}
	return filepath.Join(s.root, d)
}

// pairingProblems warns about spaces/W-NNNN directories without an item,
// W-NNNN directories nested under another space, and open items with no
// space directory. Only when check.pairing is warn.
func (s *Store) pairingProblems(cfg Config, items []*Item) []Problem {
	if cfg.Check.Pairing != "warn" {
		return nil
	}
	dir := s.SpacesDir(cfg)
	have := map[string]bool{}
	for _, it := range items {
		have[it.ID] = true
	}
	var out []Problem
	spaces := map[string]bool{}
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return []Problem{{Path: dir, Message: err.Error(), Warning: true}}
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if !idDir.MatchString(name) {
			continue
		}
		spaces[name] = true
		if !have[name] {
			out = append(out, Problem{Path: filepath.Join(dir, name), Warning: true,
				Message: fmt.Sprintf("orphan space %s has no item %s", filepath.Join(dir, name), name+".yaml")})
		}
		_ = filepath.WalkDir(filepath.Join(dir, name), func(p string, d os.DirEntry, err error) error {
			if err == nil && d.IsDir() && p != filepath.Join(dir, name) && idDir.MatchString(d.Name()) {
				out = append(out, Problem{Path: p, Warning: true,
					Message: fmt.Sprintf("nested space %s sits under space %s", p, name)})
			}
			return nil
		})
	}
	if err == nil {
		for _, it := range items {
			if it.Open() && !spaces[it.ID] {
				out = append(out, Problem{Path: it.Path, Warning: true,
					Message: fmt.Sprintf("%s: open item has no space directory under %s", it.ID, dir)})
			}
		}
	}
	return out
}

// writeOps are the event ops that change an item; all of them can carry an
// actor.
func (s *Store) actorProblems(cfg Config) []Problem {
	if cfg.Check.Actor != "warn" && !cfg.RequireActor {
		return nil
	}
	f, err := os.Open(s.eventsPath())
	if err != nil {
		return nil
	}
	defer f.Close()
	per := map[string][]string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var ev Event
		if json.Unmarshal(sc.Bytes(), &ev) != nil || ev.Actor != "" || ev.ID == "" {
			continue
		}
		per[ev.ID] = append(per[ev.ID], ev.Op)
	}
	ids := make([]string, 0, len(per))
	for id := range per {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []Problem
	for _, id := range ids {
		out = append(out, Problem{Path: s.eventsPath(), Warning: true,
			Message: fmt.Sprintf("%s: %d events in %s have no actor (%s)", id, len(per[id]), EventsFile, strings.Join(per[id], ", "))})
	}
	return out
}

// BoardPath is where the board is written: board.out relative to the store,
// else board.html.
func (s *Store) BoardPath(cfg Config) string {
	out := cfg.Board.Out
	if out == "" {
		out = "board.html"
	}
	if filepath.IsAbs(out) {
		return out
	}
	return filepath.Join(s.root, out)
}

// BoardStale reports why the board is out of date, or "" when it is current
// or not in use. Use file times so hand edits count even when updated_at
// stays unchanged. The event log's contents are never used for this check.
func (s *Store) BoardStale(cfg Config, items []*Item) string {
	path := s.BoardPath(cfg)
	fi, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) && cfg.Board.Auto {
			return fmt.Sprintf("board.auto is set but %s does not exist: run work board", path)
		}
		return ""
	}
	var newest time.Time
	var who string
	for _, it := range items {
		if source, err := os.Stat(it.Path); err == nil && source.ModTime().After(newest) {
			newest, who = source.ModTime(), it.ID
		}
	}
	if source, err := os.Stat(s.eventsPath()); err == nil && source.ModTime().After(newest) {
		newest, who = source.ModTime(), EventsFile
	}
	if !newest.IsZero() && fi.ModTime().Before(newest) {
		return fmt.Sprintf("board %s is older than %s (modified %s): run work board", path, who, newest.Format(time.RFC3339Nano))
	}
	return ""
}

func (s *Store) boardProblems(cfg Config, items []*Item) []Problem {
	if msg := s.BoardStale(cfg, items); msg != "" {
		return []Problem{{Path: s.BoardPath(cfg), Message: msg, Warning: true}}
	}
	return nil
}

// GitDrift lists .work paths git reports as untracked or modified. It is
// empty outside a git repository.
func (s *Store) GitDrift() ([]Problem, error) {
	root, err := filepath.Abs(s.root)
	if err != nil {
		return nil, err
	}
	out, err := gitOut(root, "status", "--porcelain", "--untracked-files=all", "--", ".")
	if err != nil {
		return nil, nil
	}
	top, _ := gitOut(root, "rev-parse", "--show-toplevel")
	top = strings.TrimSpace(top)
	var probs []Problem
	for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if len(l) < 4 {
			continue
		}
		kind := "modified"
		if strings.HasPrefix(l, "??") {
			kind = "untracked"
		}
		probs = append(probs, Problem{Path: filepath.Join(top, strings.TrimSpace(l[3:])), Warning: true,
			Message: fmt.Sprintf("%s in git: %s", kind, strings.TrimSpace(l[3:]))})
	}
	return probs, nil
}

// WriteBoard renders the board of this store to path under the store lock
// and swaps it in atomically, so a reader sees the old or the new file and
// concurrent writers cannot leave an older render behind. It returns the
// number of items drawn and the files that failed to load.
func (s *Store) WriteBoard(cfg Config, path string) (int, []LoadError, error) {
	var n int
	var bad []LoadError
	err := s.locked(func() error {
		items, b, err := s.Items()
		if err != nil {
			return err
		}
		n, bad = len(items), b
		return writeAtomic(path, RenderBoard(cfg, items, s.now()))
	})
	return n, bad, err
}
