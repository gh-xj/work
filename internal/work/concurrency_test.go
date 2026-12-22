package work

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestAllocIDRaceWithoutFlock(t *testing.T) {
	s := newStore(t, "")
	const n = 24
	var wg sync.WaitGroup
	ids := make(chan string, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, _, err := s.allocID() // placeholders are kept: nobody releases
			if err != nil {
				t.Error(err)
				return
			}
			ids <- id
		}()
	}
	wg.Wait()
	close(ids)
	seen := map[string]bool{}
	for id := range ids {
		if seen[id] {
			t.Errorf("id %s handed out twice", id)
		}
		seen[id] = true
	}
	if len(seen) != n {
		t.Errorf("got %d distinct ids, want %d", len(seen), n)
	}
}

func TestPlaceholderCountsAndIsReleased(t *testing.T) {
	s := newStore(t, "")
	if err := os.WriteFile(filepath.Join(s.itemsDir(), ".W-0007.id"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	it := mustCreate(t, s, "after a stale placeholder")
	if it.ID != "W-0008" {
		t.Errorf("id = %s, want W-0008 (placeholder reserves 7)", it.ID)
	}
	if _, err := os.Stat(filepath.Join(s.itemsDir(), ".W-0008.id")); err == nil {
		t.Error("placeholder of a written item was left behind")
	}
	// a failed create gives its id back
	if _, err := s.Create("bad", Write{Assign: []string{"nosuchfield=1"}}); err == nil {
		t.Fatal("create with an unknown field succeeded")
	}
	if _, err := os.Stat(filepath.Join(s.itemsDir(), ".W-0009.id")); err == nil {
		t.Error("placeholder of a failed create was left behind")
	}
}

func TestRevIncrementsAndIfMatch(t *testing.T) {
	s := newStore(t, "")
	it := mustCreate(t, s, "x")
	if Rev(it) != 1 {
		t.Fatalf("new item rev = %d, want 1", Rev(it))
	}
	one := 1
	it, err := s.Update(it.ID, Write{Assign: []string{"next=a"}, IfMatch: &one}, nil)
	if err != nil || Rev(it) != 2 {
		t.Fatalf("update at rev 1: rev=%d err=%v", Rev(it), err)
	}
	if _, err := s.Update(it.ID, Write{Assign: []string{"next=b"}, IfMatch: &one}, nil); err == nil || !errors.Is(err, ErrRevMismatch) {
		t.Fatalf("stale if-match: err = %v", err)
	}
	got, _ := s.Get(it.ID)
	if got.Get("next") != "a" || Rev(got) != 2 {
		t.Errorf("a refused write changed the item: next=%q rev=%d", got.Get("next"), Rev(got))
	}
	if _, err := s.Update(it.ID, Write{Assign: []string{"rev=9"}}, nil); err == nil {
		t.Error("rev is managed; set must refuse it")
	}
}

// An item written by v0.5.0 has no rev: it reads as 0 and gets 1 on its next write.
func TestRevOfLegacyItem(t *testing.T) {
	s := newStore(t, "")
	it := mustCreate(t, s, "x")
	raw, _ := os.ReadFile(it.Path)
	legacy := []byte{}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "rev:") || line == "" {
			continue
		}
		legacy = append(legacy, line+"\n"...)
	}
	os.WriteFile(it.Path, legacy, 0o644)
	got, _ := s.Get(it.ID)
	if Rev(got) != 0 {
		t.Fatalf("legacy rev = %d", Rev(got))
	}
	zero := 0
	got, err := s.Update(it.ID, Write{Assign: []string{"next=a"}, IfMatch: &zero}, nil)
	if err != nil || Rev(got) != 1 {
		t.Errorf("rev=%d err=%v", Rev(got), err)
	}
}
