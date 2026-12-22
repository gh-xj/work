package work

import (
	"strings"
	"testing"
)

const sample = `schema_version: 1
id: W-0008
title: 合入 !260
# who holds it
claimant: 告警 epic agent # inline
custom_field: keep me
nested:
    a: 1
    b: [x, y]
links:
- "!260"
- dlog:abc
created_at: 2026-10-28T09:34:29.464358Z
updated_at: 2026-10-28T09:34:29.464358Z
`

func TestDocUntouchedRoundTrip(t *testing.T) {
	d, err := ParseDoc([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	out, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != sample {
		t.Fatalf("round trip changed file:\n%s", out)
	}
}

func TestDocEditKeepsEverythingElse(t *testing.T) {
	d, _ := ParseDoc([]byte(sample))
	d.Set("claimant", "发版台")
	d.SetList("links", append(d.List("links"), "!261"))
	d.Set("status", "active")
	d.Set("next", "等 QA")
	d.Delete("custom_field")
	d.SetStamp("updated_at", "2026-12-14T23:00:00Z")
	d.Set("zz_unknown", "v")
	out, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	want := `schema_version: 1
id: W-0008
title: 合入 !260
status: active
# who holds it
claimant: 发版台 # inline
next: 等 QA
nested:
    a: 1
    b: [x, y]
links:
- "!260"
- dlog:abc
- '!261'
zz_unknown: v
created_at: 2026-10-28T09:34:29.464358Z
updated_at: 2026-12-14T23:00:00Z
`
	if string(out) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestDocIndentedSequencesStayIndented(t *testing.T) {
	src := "title: x\nlabels:\n    - a\n"
	d, _ := ParseDoc([]byte(src))
	d.SetList("links", []string{"p"})
	out, _ := d.Bytes()
	if !strings.Contains(string(out), "links:\n  - p\n") {
		t.Fatalf("got:\n%s", out)
	}
}

func TestDocNewRecordCompact(t *testing.T) {
	d := NewDoc()
	d.SetInt("schema_version", 1)
	d.Set("title", "yes")
	d.Set("description", "line1\nline2")
	d.SetList("links", []string{"a"})
	d.SetStamp("created_at", "2026-12-14T23:00:00Z")
	out, _ := d.Bytes()
	want := "schema_version: 1\ntitle: \"yes\"\nlinks:\n- a\ndescription: |-\n  line1\n  line2\ncreated_at: 2026-12-14T23:00:00Z\n"
	if string(out) != want {
		t.Fatalf("got:\n%q\nwant:\n%q", out, want)
	}
}

func TestDeleteThenSetIsOneEdit(t *testing.T) {
	d, err := ParseDoc([]byte("id: W-1\nblocked_since: 2026-01-01T00:00:00Z\nnote: keep # c\n"))
	if err != nil {
		t.Fatal(err)
	}
	d.Delete("blocked_since")
	d.Set("blocked_since", "2026-02-02T00:00:00Z")
	out, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	want := "id: W-1\nblocked_since: \"2026-02-02T00:00:00Z\"\nnote: keep # c\n"
	if got := string(out); strings.Count(got, "blocked_since") != 1 || !strings.Contains(got, "note: keep # c") {
		t.Fatalf("got %q, want one blocked_since like %q", got, want)
	}
}

func TestBlockScalarTextIsNotCompacted(t *testing.T) {
	d, err := ParseDoc([]byte("id: W-1\nlabels:\n- a\n"))
	if err != nil {
		t.Fatal(err)
	}
	desc := "Steps:\n  - a\n    - b\nend"
	d.Set("description", desc)
	d.SetList("labels", []string{"a", "b"})
	out, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseDoc(out)
	if err != nil {
		t.Fatal(err)
	}
	if got := back.Get("description"); got != desc {
		t.Fatalf("description changed: %q\nfile:\n%s", got, out)
	}
	if !strings.Contains(string(out), "labels:\n- a\n- b\n") {
		t.Fatalf("labels not compact:\n%s", out)
	}
}
