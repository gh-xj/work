package work

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Done marks an item done and records a one-line result. A cancelled item
// must be reopened with `set status=...` first.
func (s *Store) Done(id, result string, w Write) (*Item, error) {
	w.Op = "done"
	return s.Update(id, w, func(it *Item, cfg Config, _ string) error {
		if it.Status() == "cancelled" {
			return fmt.Errorf("%s is cancelled: reopen it with `work set %s status=active` before done", id, id)
		}
		it.Doc.Set("status", "done")
		it.Doc.Delete("blocked_on")
		it.Doc.Delete("ask")
		it.Doc.Delete("ask_options")
		if result != "" {
			it.Doc.Set("result", result)
		}
		var add []string
		for _, e := range w.Evidence {
			if e = strings.TrimSpace(e); e != "" {
				add = append(add, "evidence+="+e)
			}
		}
		return Apply(it, cfg, add)
	})
}

// Claim makes actor the item's claimant. It fails while someone else holds
// an unexpired claim. ttl 0 claims with no expiry. A ready item becomes
// active and remembers "ready" in pre_claim_status, so Release can put it
// back; a claim on an item in any other status leaves the status (and any
// pre_claim_status an earlier claim recorded) alone, so renewing or taking
// over a claim never loses where the item started. renewed reports that
// actor already held an unexpired claim and this call only reset its expiry.
func (s *Store) Claim(id, actor string, ttl time.Duration, w Write) (it *Item, renewed bool, err error) {
	if actor == "" {
		return nil, false, errors.New("claim needs an actor: --actor or WORK_ACTOR")
	}
	w.Actor = actor
	w.Op = "claim"
	it, err = s.Update(id, w, func(it *Item, _ Config, _ string) error {
		if !it.Open() {
			return fmt.Errorf("%s is %s", id, it.Status())
		}
		holder := it.Get("claimant")
		renewed = holder == actor && claimLive(it, s.now())
		if holder == "" {
			it.Doc.Delete("pre_claim_status") // stale: no claim it belongs to
		}
		it.Doc.Set("claimant", actor)
		if ttl > 0 {
			it.Doc.SetStamp("claim_until", Stamp(s.now().Add(ttl)))
		} else {
			it.Doc.Delete("claim_until")
		}
		if it.Status() == "ready" {
			it.Doc.Set("pre_claim_status", "ready")
			it.Doc.Set("status", "active")
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return it, renewed, nil
}

// Release clears the claim and restores the status the item had before it
// was claimed, when the claim recorded one in pre_claim_status and the item
// is still in the active state the claim put it in. An item whose status
// moved on while claimed (blocked on an ask, done, cancelled) keeps that
// status; releasing must not resurrect or unblock it. Only the claimant may
// release, unless forced.
func (s *Store) Release(id string, w Write) (*Item, error) {
	w.Op = "release"
	return s.Update(id, w, func(it *Item, _ Config, _ string) error {
		holder := it.Get("claimant")
		if holder == "" {
			return fmt.Errorf("%s is not claimed", id)
		}
		if !w.Force && holder != w.Actor {
			return fmt.Errorf("%w: %s holds %s; release as %s or use --force", ErrClaimed, holder, id, holder)
		}
		prev := it.Get("pre_claim_status")
		it.Doc.Delete("claimant")
		it.Doc.Delete("claim_until")
		it.Doc.Delete("pre_claim_status")
		if prev != "" && it.Status() == "active" && IsOpen(prev) {
			it.Doc.Set("status", prev)
		}
		return nil
	})
}

// Ask parks the item on someone: status blocked, blocked_on, the question
// and its options.
func (s *Store) Ask(id, to, question string, options []string, w Write) (*Item, error) {
	if strings.TrimSpace(question) == "" {
		return nil, errors.New("ask needs a question")
	}
	if to == "" {
		to = "owner"
	}
	w.Op = "ask"
	return s.Update(id, w, func(it *Item, _ Config, _ string) error {
		if !it.Open() {
			return fmt.Errorf("%s is %s", id, it.Status())
		}
		it.Doc.Set("blocked_on", to)
		it.Doc.Delete("blocked_since") // a new question starts a new wait
		it.Doc.Set("ask", question)
		it.Doc.SetList("ask_options", options)
		it.Doc.Set("status", "blocked")
		return nil
	})
}

// Answer records an answer to the open ask and unblocks the item. A number
// picks that option (1-based). The answer, the question and who answered go
// into the answers list, so the record stays with the item.
func (s *Store) Answer(id, answer string, w Write) (*Item, error) {
	if strings.TrimSpace(answer) == "" {
		return nil, errors.New("answer needs text")
	}
	w.Force = true // the person asked answers whoever holds the claim
	w.Op = "answer"
	return s.Update(id, w, func(it *Item, _ Config, now string) error {
		question := it.Get("ask")
		if question == "" && it.Get("blocked_on") == "" {
			return fmt.Errorf("%s has no open ask", id)
		}
		options := it.Doc.List("ask_options")
		if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= len(options) {
			answer = options[n-1]
		}
		entry := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		add := func(k string, v *yaml.Node) {
			entry.Content = append(entry.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k}, v)
		}
		add("at", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!timestamp", Value: now})
		if w.Actor != "" {
			add("by", strNode(w.Actor))
		}
		if question != "" {
			add("ask", strNode(question))
		}
		add("answer", strNode(answer))
		list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		if prev := it.Doc.Node("answers"); prev != nil && prev.Kind == yaml.SequenceNode {
			list.Content = append(list.Content, prev.Content...)
		}
		list.Content = append(list.Content, entry)
		it.Doc.SetNode("answers", list)
		it.Doc.Delete("blocked_on")
		it.Doc.Delete("ask")
		it.Doc.Delete("ask_options")
		if it.Status() == "blocked" {
			it.Doc.Set("status", "active")
		}
		return nil
	})
}

// Select returns the items matching every filter; open limits to items that
// are neither done nor cancelled.
func Select(items []*Item, filters []Filter, open bool) []*Item {
	var out []*Item
	for _, it := range items {
		if open && !it.Open() {
			continue
		}
		if MatchAll(it, filters) {
			out = append(out, it)
		}
	}
	return out
}

// Problem is one finding of Check.
type Problem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
	Warning bool   `json:"warning,omitempty"`
}

// Check validates every file: it parses, its fields fit the declarations
// and rules, parent points at an existing item, ids are unique. Expired
// claims are warnings.
func (s *Store) Check() ([]Problem, error) {
	cfg, err := s.Config()
	if err != nil {
		return nil, err
	}
	items, bad, err := s.Items()
	if err != nil {
		return nil, err
	}
	var out []Problem
	if cfg.Version > ConfigVersion {
		out = append(out, Problem{Path: s.configPath(), Message: fmt.Sprintf("config.yaml: version %d is newer than this work supports (%d): upgrade work if other commands misbehave", cfg.Version, ConfigVersion), Warning: true})
	}
	for _, b := range bad {
		out = append(out, Problem{Path: b.Path, Message: b.Err.Error()})
	}
	ids := map[string]string{}
	for _, it := range items {
		ids[it.ID] = it.Path
	}
	seen := map[string]string{}
	now := s.now()
	opened := map[string]*Store{}
	for _, it := range items {
		out = append(out, s.linkProblems(it, opened)...)
		for _, e := range Validate(it, cfg, func(id string) bool { _, ok := ids[id]; return ok }) {
			out = append(out, Problem{Path: it.Path, Message: e.Error()})
		}
		for _, e := range RuleWarnings(it, cfg) {
			out = append(out, Problem{Path: it.Path, Message: e.Error(), Warning: true})
		}
		if own := it.Get("id"); own != "" {
			if prev, ok := seen[own]; ok {
				out = append(out, Problem{Path: it.Path, Message: fmt.Sprintf("id %s also used by %s", own, prev)})
			}
			seen[own] = it.Path
		}
		if until := it.Get("claim_until"); until != "" {
			if t, err := time.Parse(time.RFC3339, until); err == nil && now.After(t) && it.Open() {
				out = append(out, Problem{Path: it.Path, Message: fmt.Sprintf("%s: claim by %s expired %s", it.ID, it.Get("claimant"), until), Warning: true})
			}
		}
	}
	if err := cfg.StageError(); err != nil {
		out = append(out, Problem{Path: s.configPath(), Message: err.Error()})
	} else if n := cfg.UnmatchedCount(items); n > 0 {
		out = append(out, Problem{Path: s.configPath(), Message: fmt.Sprintf("board.stages: %d items match no stage and show as %s", n, UnmatchedStage), Warning: true})
	}
	out = append(out, s.extraProblems(cfg, items)...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// MigrationResult lists what Migrate changed (or would change).
type MigrationResult struct {
	DryRun  bool     `json:"dry_run"`
	Changes []string `json:"changes"`
}

// Migrate brings an older store to this version, idempotently:
//   - items without schema_version get one;
//   - config.yaml loses the counters and timestamps older versions kept;
//   - open inbox entries become items (source_inbox_id records where from);
//   - unexpired leases become claimant + claim_until on their item;
//   - the inbox/, leases/ and types/ directories are then removed, unless one
//     of their entries could not be read.
func (s *Store) Migrate(dryRun bool) (MigrationResult, error) {
	res := MigrationResult{DryRun: dryRun, Changes: []string{}}
	if _, err := s.Config(); err != nil {
		return res, err
	}
	err := s.locked(func() error {
		// config.yaml
		data, err := os.ReadFile(s.configPath())
		if err != nil {
			return err
		}
		cfgDoc, err := ParseDoc(data)
		if err != nil {
			return fmt.Errorf("config.yaml: %w", err)
		}
		for _, k := range []string{"counters", "created_at", "updated_at"} {
			if cfgDoc.Node(k) != nil {
				cfgDoc.Delete(k)
				res.Changes = append(res.Changes, "config.yaml: removed "+k)
			}
		}
		if !dryRun {
			out, err := cfgDoc.Bytes()
			if err != nil {
				return err
			}
			if string(out) != string(data) {
				if err := writeAtomic(s.configPath(), out); err != nil {
					return err
				}
			}
		}
		// items
		items, bad, err := s.Items()
		if err != nil {
			return err
		}
		for _, b := range bad {
			res.Changes = append(res.Changes, "skipped unreadable "+b.Error())
		}
		unreadable := 0
		fromInbox := map[string]bool{}
		for _, it := range items {
			if src := it.Get("source_inbox_id"); src != "" {
				fromInbox[src] = true
			}
			if !it.Doc.Has("schema_version") {
				it.Doc.SetInt("schema_version", SchemaVersion)
				res.Changes = append(res.Changes, it.ID+": added schema_version")
				if !dryRun {
					if err := s.save(it); err != nil {
						return err
					}
				}
			}
		}
		// inbox
		inbox, _ := filepath.Glob(filepath.Join(s.root, "inbox", "IN-*.yaml"))
		sort.Strings(inbox)
		next := 0
		for _, p := range inbox {
			in, err := readItem(p)
			if err != nil {
				res.Changes = append(res.Changes, "skipped unreadable "+p)
				unreadable++
				continue
			}
			if in.Get("status") != "open" || fromInbox[in.ID] {
				continue
			}
			id, err := s.nextID()
			if err != nil {
				return err
			}
			if dryRun {
				n, _ := strconv.Atoi(strings.TrimPrefix(id, "W-"))
				n += next
				next++
				id = fmt.Sprintf("W-%04d", n)
			}
			doc := NewDoc()
			doc.SetInt("schema_version", SchemaVersion)
			doc.Set("id", id)
			doc.Set("title", in.Get("title"))
			doc.Set("status", "ready")
			if body := in.Get("body"); body != "" {
				doc.Set("description", body)
			}
			doc.SetList("labels", in.Doc.List("labels"))
			doc.Set("source_inbox_id", in.ID)
			doc.SetStamp("created_at", s.stamp())
			doc.SetStamp("updated_at", s.stamp())
			res.Changes = append(res.Changes, fmt.Sprintf("%s: new item from inbox %s", id, in.ID))
			if !dryRun {
				if err := writeAtomic(s.ItemPath(id), mustBytes(doc)); err != nil {
					return err
				}
			}
		}
		// leases
		leases, _ := filepath.Glob(filepath.Join(s.root, "leases", "W-*.yaml"))
		sort.Strings(leases)
		for _, p := range leases {
			l, err := readItem(p)
			if err != nil {
				res.Changes = append(res.Changes, "skipped unreadable "+p)
				unreadable++
				continue
			}
			until, err := time.Parse(time.RFC3339, l.Get("expires_at"))
			if err != nil || !s.now().Before(until) {
				continue
			}
			actor := ""
			if n := l.Doc.Node("actor"); n != nil && n.Kind == yaml.MappingNode {
				for i := 0; i+1 < len(n.Content); i += 2 {
					if n.Content[i].Value == "id" {
						actor = n.Content[i+1].Value
					}
				}
			}
			it, err := s.Get(l.ID)
			if err != nil || actor == "" || it.Get("claimant") != "" {
				continue
			}
			it.Doc.Set("claimant", actor)
			it.Doc.SetStamp("claim_until", Stamp(until))
			res.Changes = append(res.Changes, fmt.Sprintf("%s: lease of %s became claimant", it.ID, actor))
			if !dryRun {
				if err := s.save(it); err != nil {
					return err
				}
			}
		}
		// legacy directories: everything they held that still matters has
		// been carried over above, so they go, unless an entry could not be
		// read (then it stays for a person to look at).
		if unreadable == 0 {
			for _, dir := range []string{"inbox", "leases", "types"} {
				p := filepath.Join(s.root, dir)
				n := countFiles(p)
				if n < 0 {
					continue
				}
				res.Changes = append(res.Changes, fmt.Sprintf("removed %s/ (%d files)", dir, n))
				if !dryRun {
					if err := os.RemoveAll(p); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	return res, err
}

// countFiles counts the regular files under dir, or returns -1 when dir does
// not exist.
func countFiles(dir string) int {
	if _, err := os.Stat(dir); err != nil {
		return -1
	}
	n := 0
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func mustBytes(d *Doc) []byte {
	b, err := d.Bytes()
	if err != nil {
		panic(err)
	}
	return b
}
