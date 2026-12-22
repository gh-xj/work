// Package work implements the local-first store behind the work CLI: one
// YAML file per work item under .work/items, written without losing anything
// the CLI does not know about.
package work

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// DefaultStoreDir is the repository-relative store path used by the CLI.
const DefaultStoreDir = ".work"

// SchemaVersion is written into every new item.
const SchemaVersion = 1

// ConfigVersion is the newest config.yaml `version` this binary understands.
// A config that says more was probably written by a newer work. Hand-written
// configs already say `version: 2` casually, so this only makes `check` warn;
// loading never fails on it.
const ConfigVersion = 1

var (
	ErrNotInitialized = errors.New("work store is not initialized")
	ErrNotFound       = errors.New("work item not found")
	ErrStoreLocked    = errors.New("work store is locked")
	ErrClaimed        = errors.New("work item is claimed by someone else")
	ErrRevMismatch    = errors.New("work item changed since it was read")
)

var idPattern = regexp.MustCompile(`^W-(\d{4,})$`)

const lockTimeout = 10 * time.Second

const defaultConfig = `version: 1
# Declare item fields beyond the core ones; work set refuses undeclared keys.
# fields:
#   epic:
#     type: enum          # line | text | enum | list | ref | time
#     values: [api, web]
#     required: true
# rules:
#   - when: [blocked_on=owner]
#     require: [ask!=]
# views:
#   mine: [claimant=me]
`

const defaultGitignore = `.lock
.*.tmp
.W-*.id
board.html
`

// Store is a .work directory.
type Store struct {
	root string
	now  func() time.Time
	cfg  *Config
}

// New returns a Store rooted at path; "" means .work.
func New(path string) *Store {
	if path == "" {
		path = DefaultStoreDir
	}
	return &Store{root: path, now: time.Now}
}

// SetClock replaces the clock; tests use it.
func (s *Store) SetClock(now func() time.Time) { s.now = now }

// Root returns the store directory.
func (s *Store) Root() string { return s.root }

func (s *Store) itemsDir() string   { return filepath.Join(s.root, "items") }
func (s *Store) configPath() string { return filepath.Join(s.root, "config.yaml") }

// ItemPath returns the file of an item id.
func (s *Store) ItemPath(id string) string { return filepath.Join(s.itemsDir(), id+".yaml") }

// Stamp formats t the way work writes timestamps.
func Stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }

func (s *Store) stamp() string { return Stamp(s.now()) }

// Init creates the store layout; files that exist are left alone.
func (s *Store) Init() error {
	if err := os.MkdirAll(s.itemsDir(), 0o755); err != nil {
		return err
	}
	for path, body := range map[string]string{
		s.configPath():                      defaultConfig,
		filepath.Join(s.root, ".gitignore"): defaultGitignore,
	} {
		if _, err := os.Stat(path); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := writeAtomic(path, []byte(body)); err != nil {
			return err
		}
	}
	return nil
}

// Config loads config.yaml once.
func (s *Store) Config() (Config, error) {
	if s.cfg != nil {
		return *s.cfg, nil
	}
	cfg, err := LoadConfig(s.configPath())
	if err != nil {
		return Config{}, err
	}
	s.cfg = &cfg
	return cfg, nil
}

// Item is one work item file.
type Item struct {
	ID   string
	Path string
	Doc  *Doc
}

// Rev is how many times work has written the item: every write adds one.
// A file from before v0.6 has no rev and reads as 0.
func Rev(it *Item) int {
	n, _ := strconv.Atoi(it.Doc.Get("rev"))
	return n
}

// Get returns the scalar value of key.
func (it *Item) Get(key string) string { return it.Doc.Get(key) }

// Status returns the item's status.
func (it *Item) Status() string { return it.Doc.Get("status") }

// Open reports whether the item is neither done nor cancelled.
func (it *Item) Open() bool { return IsOpen(it.Status()) }

// Map returns every key of the item.
func (it *Item) Map() map[string]any { return it.Doc.Map() }

// LoadError names a file that could not be read as an item.
type LoadError struct {
	Path string
	Err  error
}

func (e LoadError) Error() string { return fmt.Sprintf("%s: %v", e.Path, e.Err) }

func readItem(path string) (*Item, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	doc, err := ParseDoc(data)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSuffix(filepath.Base(path), ".yaml")
	return &Item{ID: id, Path: path, Doc: doc}, nil
}

// Items reads every item. A file that fails to parse is skipped and
// returned as a LoadError, so one bad file never hides the rest.
func (s *Store) Items() ([]*Item, []LoadError, error) {
	if _, err := s.Config(); err != nil {
		return nil, nil, err
	}
	paths, err := filepath.Glob(filepath.Join(s.itemsDir(), "W-*.yaml"))
	if err != nil {
		return nil, nil, err
	}
	sort.Strings(paths)
	var items []*Item
	var bad []LoadError
	for _, p := range paths {
		if !idPattern.MatchString(strings.TrimSuffix(filepath.Base(p), ".yaml")) {
			continue
		}
		it, err := readItem(p)
		if err != nil {
			bad = append(bad, LoadError{Path: p, Err: err})
			continue
		}
		items = append(items, it)
	}
	return items, bad, nil
}

// Get reads one item.
func (s *Store) Get(id string) (*Item, error) {
	if _, err := s.Config(); err != nil {
		return nil, err
	}
	if !idPattern.MatchString(id) {
		return nil, fmt.Errorf("bad id %q: expected W-NNNN", id)
	}
	it, err := readItem(s.ItemPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.ItemPath(id), err)
	}
	return it, nil
}

// nextID is one more than the highest id in items/, counting ids that are
// reserved by a placeholder (see allocID) but not written yet.
func (s *Store) nextID() (string, error) {
	entries, err := os.ReadDir(s.itemsDir())
	if err != nil {
		return "", err
	}
	max := 0
	for _, e := range entries {
		name := strings.TrimSuffix(strings.TrimSuffix(e.Name(), ".yaml"), ".id")
		m := idPattern.FindStringSubmatch(strings.TrimPrefix(name, "."))
		if m == nil {
			continue
		}
		if n, err := strconv.Atoi(m[1]); err == nil && n > max {
			max = n
		}
	}
	return fmt.Sprintf("W-%04d", max+1), nil
}

// allocID reserves the next free id by creating its placeholder file
// items/.W-NNNN.id with O_EXCL. The kernel makes that create atomic, so two
// writers racing for an id (even ones that do not share the flock, such as
// two machines on one synced folder that see the same listing) can never
// both win it: the loser sees EEXIST and takes the next number. The caller
// writes the item and then calls release, or releases to give the id up.
func (s *Store) allocID() (id string, release func(), err error) {
	for {
		id, err = s.nextID()
		if err != nil {
			return "", nil, err
		}
		path := filepath.Join(s.itemsDir(), "."+id+".id")
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue // lost the race: nextID now sees the winner's placeholder
		}
		if err != nil {
			return "", nil, err
		}
		f.Close()
		return id, func() { os.Remove(path) }, nil
	}
}

// Write is how callers describe a change: assignments plus who made it.
type Write struct {
	Assign []string // key=value, key+=value, key-=value
	Actor  string   // recorded as updated_by when set
	Force  bool     // write even when someone else holds an unexpired claim

	Evidence []string // Done: entries added to the evidence list
	IfMatch  *int     // Update: fail unless the item is still at this rev
	Op       string   // name recorded in the event log; "set" when empty
}

// ErrActorRequired is returned by writes to a store with require_actor set.
var ErrActorRequired = errors.New("work: this store requires an actor: pass --actor or set WORK_ACTOR")

// Create adds an item and returns it.
func (s *Store) Create(title string, w Write) (*Item, error) {
	cfg, err := s.Config()
	if err != nil {
		return nil, err
	}
	if cfg.RequireActor && w.Actor == "" {
		return nil, ErrActorRequired
	}
	var out *Item
	err = s.locked(func() error {
		id, release, err := s.allocID()
		if err != nil {
			return err
		}
		defer release()
		now := s.stamp()
		doc := NewDoc()
		doc.SetInt("schema_version", SchemaVersion)
		doc.Set("id", id)
		doc.Set("title", title)
		doc.Set("status", "ready")
		doc.SetStamp("created_at", now)
		it := &Item{ID: id, Path: s.ItemPath(id), Doc: doc}
		if err := Apply(it, cfg, w.Assign); err != nil {
			return err
		}
		if err := s.finish(it, cfg, w, now); err != nil {
			return err
		}
		if _, err := os.Stat(it.Path); err == nil {
			return fmt.Errorf("%s already exists", it.Path)
		}
		out = it
		if err := s.save(it); err != nil {
			return err
		}
		return s.logWrite("new", it, nil, w.Actor)
	})
	return out, err
}

// Update changes one item under the store lock. fn may edit the item; the
// result is validated and stamped before it is written.
func (s *Store) Update(id string, w Write, fn func(it *Item, cfg Config, now string) error) (*Item, error) {
	cfg, err := s.Config()
	if err != nil {
		return nil, err
	}
	if cfg.RequireActor && w.Actor == "" {
		return nil, ErrActorRequired
	}
	var out *Item
	err = s.locked(func() error {
		it, err := s.Get(id)
		if err != nil {
			return err
		}
		now := s.stamp()
		if w.IfMatch != nil && Rev(it) != *w.IfMatch {
			return fmt.Errorf("%w: %s is at rev %d, not %d: read it again and retry", ErrRevMismatch, it.ID, Rev(it), *w.IfMatch)
		}
		if !w.Force {
			if err := claimConflict(it, w.Actor, s.now()); err != nil {
				return err
			}
		}
		before := fixedValues(it, cfg)
		was := it.Map()
		if fn != nil {
			if err := fn(it, cfg, now); err != nil {
				return err
			}
		}
		if err := Apply(it, cfg, w.Assign); err != nil {
			return err
		}
		if !w.Force {
			for key, v := range before {
				if it.Doc.Get(key) != v {
					return fmt.Errorf("%s: %s is fixed once set (%q); use --force to change it", it.ID, key, v)
				}
			}
		}
		if err := s.finish(it, cfg, w, now); err != nil {
			return err
		}
		out = it
		if err := s.save(it); err != nil {
			return err
		}
		op := w.Op
		if op == "" {
			op = "set"
		}
		return s.logWrite(op, it, was, w.Actor)
	})
	return out, err
}

// fixedValues returns the set values of fields declared fixed.
func fixedValues(it *Item, cfg Config) map[string]string {
	out := map[string]string{}
	for _, k := range cfg.FieldNames() {
		if f, _ := cfg.Field(k); f.Fixed && it.Doc.Get(k) != "" {
			out[k] = it.Doc.Get(k)
		}
	}
	return out
}

// finish derives the stamps and validates.
func (s *Store) finish(it *Item, cfg Config, w Write, now string) error {
	if it.Doc.Get("blocked_on") == "" {
		it.Doc.Delete("blocked_on")
		it.Doc.Delete("blocked_since")
	} else if !it.Doc.Has("blocked_since") {
		it.Doc.SetStamp("blocked_since", now)
	}
	if it.Status() == "done" {
		if !it.Doc.Has("completed_at") {
			it.Doc.SetStamp("completed_at", now)
		}
	} else {
		it.Doc.Delete("completed_at")
	}
	if it.Doc.Get("claimant") == "" {
		it.Doc.Delete("claimant")
		it.Doc.Delete("claim_until")
		it.Doc.Delete("pre_claim_status")
	}
	it.Doc.SetStamp("updated_at", now)
	it.Doc.SetInt("rev", Rev(it)+1)
	if w.Actor != "" {
		it.Doc.Set("updated_by", w.Actor)
	}
	errs := Validate(it, cfg, func(id string) bool {
		_, err := os.Stat(s.ItemPath(id))
		return err == nil
	})
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

func (s *Store) save(it *Item) error {
	data, err := it.Doc.Bytes()
	if err != nil {
		return err
	}
	return writeAtomic(it.Path, data)
}

// claimLive reports whether the item's claim is still in force. A claim
// without claim_until never expires; an unparseable claim_until counts as
// live, so a hand-edited file fails safe.
func claimLive(it *Item, now time.Time) bool {
	if it.Doc.Get("claimant") == "" {
		return false
	}
	until := it.Doc.Get("claim_until")
	if until == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339, until)
	return err != nil || now.Before(t)
}

// ClaimExpired reports whether it has a claimant whose claim_until has
// passed. It never changes status: an expired claim still leaves the item
// in whatever status Claim put it in (usually active), claimable by anyone
// (see claimConflict), but otherwise unchanged until claimed, released or
// --force taken over. Read-only displays (ls) use this to flag a claim that
// looks live but is not, without inventing a new status (INV-7).
func ClaimExpired(it *Item, now time.Time) bool {
	return it.Doc.Get("claimant") != "" && !claimLive(it, now)
}

// claimConflict refuses a write by someone other than the holder of an
// unexpired claim.
func claimConflict(it *Item, actor string, now time.Time) error {
	holder := it.Doc.Get("claimant")
	if holder == "" || actor == "" || holder == actor || !claimLive(it, now) {
		return nil
	}
	return fmt.Errorf("%w: %s holds %s (use --force to override)", ErrClaimed, holder, it.ID)
}

// locked runs fn holding an exclusive flock on .work/.lock. The kernel drops
// the lock when the process exits, so a killed writer leaves nothing behind.
func (s *Store) locked(fn func() error) error {
	if err := os.MkdirAll(s.root, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(s.root, ".lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	deadline := time.Now().Add(lockTimeout)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%w: another work command holds %s", ErrStoreLocked, f.Name())
		}
		time.Sleep(50 * time.Millisecond)
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN) //nolint:errcheck
	return fn()
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Now returns the store's clock.
func (s *Store) Now() time.Time { return s.now() }
