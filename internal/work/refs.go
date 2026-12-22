package work

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	refPattern       = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_-]*):(W-\d{4,})$`)
	storeNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
)

// ParseRef splits a cross-store reference "store:W-NNNN". A plain id, or
// anything else (a URL in links, say), is not a reference.
func ParseRef(s string) (store, id string, ok bool) {
	m := refPattern.FindStringSubmatch(s)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// OtherStore opens the store registered under name in config.yaml's
// stores: map. A relative path is relative to the directory that holds this
// store (the repository root, for .work); ~ is the home directory.
func (s *Store) OtherStore(name string) (*Store, error) {
	cfg, err := s.Config()
	if err != nil {
		return nil, err
	}
	path, ok := cfg.Stores[name]
	if !ok {
		return nil, fmt.Errorf("store %q is not registered: add it under stores: in %s", name, s.configPath())
	}
	return New(s.resolveStorePath(path)), nil
}

func (s *Store) resolveStorePath(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}
	if filepath.IsAbs(path) {
		return path
	}
	root, err := filepath.Abs(s.root)
	if err != nil {
		root = s.root
	}
	return filepath.Join(filepath.Dir(root), path)
}

// Resolve turns a command's id argument into the store and plain id it
// names: "W-0001" is in s, "other:W-0001" is in the registered store other.
func (s *Store) Resolve(ref string) (*Store, string, error) {
	name, id, ok := ParseRef(ref)
	if !ok {
		return s, ref, nil
	}
	other, err := s.OtherStore(name)
	if err != nil {
		return nil, "", err
	}
	return other, id, nil
}

func (c Config) validateStores() error {
	for name, path := range c.Stores {
		if !storeNamePattern.MatchString(name) {
			return fmt.Errorf("config.yaml: stores.%s: names start with a letter and use letters, digits, - and _", name)
		}
		if strings.TrimSpace(path) == "" {
			return fmt.Errorf("config.yaml: stores.%s needs a path", name)
		}
	}
	return nil
}

// linkProblems reports the cross-store links of it that do not resolve.
// They are warnings: another store may simply not be checked out here.
func (s *Store) linkProblems(it *Item, opened map[string]*Store) []Problem {
	var out []Problem
	warn := func(format string, args ...any) {
		out = append(out, Problem{Path: it.Path, Message: fmt.Sprintf("%s: "+format, append([]any{it.ID}, args...)...), Warning: true})
	}
	for _, l := range it.Doc.List("links") {
		name, id, ok := ParseRef(l)
		if !ok {
			continue
		}
		other, seen := opened[name]
		if !seen {
			o, err := s.OtherStore(name)
			if err != nil {
				warn("link %s: %v", l, err)
				opened[name] = nil
				continue
			}
			other = o
			opened[name] = o
		}
		if other == nil {
			continue
		}
		if _, err := other.Get(id); err != nil {
			warn("link %s: %v", l, err)
		}
	}
	return out
}

// StoreInfo describes one registered store for `work stores`.
type StoreInfo struct {
	Name      string         `json:"name"`
	Path      string         `json:"path"`
	Exists    bool           `json:"exists"`
	Items     int            `json:"items"`
	Status    map[string]int `json:"status"`
	UpdatedAt string         `json:"updated_at,omitempty"` // newest updated_at of any item
	Error     string         `json:"error,omitempty"`
}

// Stores summarises every store under stores: in config.yaml, by name. It
// reads the registry and the item files each time; nothing is cached.
func (s *Store) Stores() ([]StoreInfo, error) {
	cfg, err := s.Config()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(cfg.Stores))
	for n := range cfg.Stores {
		names = append(names, n)
	}
	sort.Strings(names)
	out := []StoreInfo{}
	for _, n := range names {
		other := New(s.resolveStorePath(cfg.Stores[n]))
		info := StoreInfo{Name: n, Path: other.Root(), Status: map[string]int{}}
		if _, err := os.Stat(other.configPath()); err != nil {
			info.Error = "not initialized here (no config.yaml)"
			out = append(out, info)
			continue
		}
		info.Exists = true
		items, bad, err := other.Items()
		if err != nil {
			info.Error = err.Error()
		} else if len(bad) > 0 {
			info.Error = fmt.Sprintf("%d unreadable item files", len(bad))
		}
		for _, it := range items {
			info.Items++
			info.Status[it.Status()]++
			if u := it.Get("updated_at"); u > info.UpdatedAt {
				info.UpdatedAt = u
			}
		}
		out = append(out, info)
	}
	return out, nil
}
