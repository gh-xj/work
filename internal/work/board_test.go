package work

import (
	"strings"
	"testing"
	"time"
)

var boardNow = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

func boardItem(t *testing.T, id string, kv ...string) *Item {
	t.Helper()
	var b strings.Builder
	b.WriteString("id: " + id + "\n")
	for i := 0; i+1 < len(kv); i += 2 {
		if strings.HasPrefix(kv[i+1], "[") {
			b.WriteString(kv[i] + ": " + kv[i+1] + "\n")
		} else {
			b.WriteString(kv[i] + ": " + yamlQuote(kv[i+1]) + "\n")
		}
	}
	d, err := ParseDoc([]byte(b.String()))
	if err != nil {
		t.Fatalf("%s: %v\n%s", id, err, b.String())
	}
	return &Item{ID: id, Doc: d}
}

func yamlQuote(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

func ago(d time.Duration) string { return Stamp(boardNow.Add(-d)) }

func render(cfg Config, items ...*Item) string {
	return string(RenderBoard(cfg, items, boardNow))
}

func TestBoardEscapes(t *testing.T) {
	out := render(Config{Board: Board{Title: "T & <b>", Note: `"n"`}},
		boardItem(t, "W-0001", "title", "<script>alert(1)</script>", "status", "ready",
			"links", `[ "https://x.test/?a=1&b=<2>", "dlog:<x>" ]`))
	if strings.Contains(out, "<script>") {
		t.Fatal("unescaped <script> in output")
	}
	for _, want := range []string{
		"&lt;script&gt;alert(1)&lt;/script&gt;",
		"<h1>T &amp; &lt;b&gt;</h1>",
		"&#34;n&#34;",
		`<a href="https://x.test/?a=1&amp;b=&lt;2&gt;">`,
		"<code>dlog:&lt;x&gt;</code>",
		`<meta http-equiv="refresh" content="60">`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(out, "<script") || strings.Contains(out, "<link") {
		t.Error("board must be self-contained with no script or external stylesheet")
	}
}

func TestBoardDefaults(t *testing.T) {
	out := render(Config{})
	for _, want := range []string{"<title>Work board</title>", "Waiting on you (0)", "2026-12-14 12:00 UTC"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestBoardWaitingOrder(t *testing.T) {
	out := render(Config{},
		boardItem(t, "W-0001", "title", "newer", "status", "blocked", "blocked_on", "owner",
			"blocked_since", ago(3*time.Hour), "ask", "sign it"),
		boardItem(t, "W-0002", "title", "older", "status", "blocked", "blocked_on", "owner",
			"blocked_since", ago(3*24*time.Hour), "ask", "pick one", "ask_options", `[ "ship", "hold" ]`),
		boardItem(t, "W-0003", "title", "not waiting", "status", "active"),
		boardItem(t, "W-0004", "title", "closed", "status", "done", "blocked_on", "owner"),
	)
	sec := between(t, out, `<section class="wait">`, "</section>")
	if !strings.Contains(sec, "Waiting on you (2)") {
		t.Fatalf("want 2 waiting, got:\n%s", sec)
	}
	i1, i2 := strings.Index(sec, "W-0002"), strings.Index(sec, "W-0001")
	if i1 < 0 || i2 < 0 || i1 > i2 {
		t.Errorf("oldest blocked_since must come first: W-0002@%d W-0001@%d", i1, i2)
	}
	if strings.Contains(sec, "W-0003") || strings.Contains(sec, "W-0004") {
		t.Error("only open items with blocked_on belong in waiting")
	}
	for _, want := range []string{"<ol><li>ship</li><li>hold</li></ol>", "3d ago", "3h ago", "sign it"} {
		if !strings.Contains(sec, want) {
			t.Errorf("waiting section missing %q", want)
		}
	}
}

func TestBoardWaitingCustomFilter(t *testing.T) {
	out := render(Config{Board: Board{Waiting: []string{"blocked_on=owner"}, WaitLabel: "等你"}},
		boardItem(t, "W-0001", "title", "a", "status", "blocked", "blocked_on", "owner"),
		boardItem(t, "W-0002", "title", "b", "status", "blocked", "blocked_on", "vendor"),
	)
	sec := between(t, out, `<section class="wait">`, "</section>")
	if !strings.Contains(sec, "等你 (1)") || strings.Contains(sec, "W-0002") {
		t.Errorf("custom waiting filter not applied:\n%s", sec)
	}
}

func TestBoardGroupingAndCard(t *testing.T) {
	cfg := Config{
		Statuses: map[string]string{"active": "进行中"},
		Fields:   map[string]Field{"epic": {Type: TypeEnum, Values: []string{"alert", "data"}, Labels: map[string]string{"alert": "告警"}}},
		Board: Board{
			GroupBy: "epic",
			Card:    []string{"type=epic"},
			First:   []string{"data"},
		},
	}
	out := render(cfg,
		boardItem(t, "W-0001", "title", "alert epic", "status", "active", "epic", "alert", "type", "epic",
			"description", "mission <m>", "next", "milestone 2", "claimant", "agent-a"),
		boardItem(t, "W-0002", "title", "alert task", "status", "active", "epic", "alert"),
		boardItem(t, "W-0003", "title", "data task", "status", "ready", "epic", "data"),
		boardItem(t, "W-0004", "title", "loose task", "status", "ready"),
	)
	iData, iAlert, iNone := strings.Index(out, "<h2>data (1)</h2>"), strings.Index(out, "<h2>告警 (1)</h2>"), strings.Index(out, "<h2>No epic (1)</h2>")
	if iData < 0 || iAlert < 0 || iNone < 0 {
		t.Fatalf("missing group headings: data=%d alert=%d none=%d\n%s", iData, iAlert, iNone, out)
	}
	if !(iData < iAlert && iAlert < iNone) {
		t.Errorf("group order: want data (First), 告警, then ungrouped; got %d %d %d", iData, iAlert, iNone)
	}
	alert := out[iAlert:iNone]
	for _, want := range []string{`<p class="mission" id="W-0001"><a class="id" href="#W-0001">W-0001</a> · <b>alert epic</b>`, "mission &lt;m&gt;", "milestone 2", "agent-a", "W-0002", `<span class="chip s-active">进行中</span>`} {
		if !strings.Contains(alert, want) {
			t.Errorf("alert group missing %q", want)
		}
	}
	if strings.Contains(alert, `<td class="id">W-0001</td>`) {
		t.Error("the card item must not also appear as a row")
	}
}

func TestBoardCardByGroupKey(t *testing.T) {
	cfg := Config{Board: Board{GroupBy: "parent", Card: []string{"type=epic"}}}
	out := render(cfg,
		boardItem(t, "W-0001", "title", "Parent epic", "status", "active", "type", "epic"),
		boardItem(t, "W-0002", "title", "child", "status", "ready", "parent", "W-0001"),
	)
	if !strings.Contains(out, "<h2>Parent epic (1)</h2>") || !strings.Contains(out, `<p class="mission" id="W-0001">`) {
		t.Errorf("card whose id is the group key should head that group:\n%s", out)
	}
	if strings.Contains(out, "No parent") {
		t.Error("a card that heads its child group must not open a group of its own")
	}
}

func TestBoardStale(t *testing.T) {
	out := render(Config{},
		boardItem(t, "W-0001", "title", "fresh", "status", "active", "updated_at", ago(3*time.Hour)),
		boardItem(t, "W-0002", "title", "old", "status", "active", "updated_at", ago(3*24*time.Hour)),
	)
	if !strings.Contains(out, `<td class="n stale">3d ago</td>`) {
		t.Error("item older than 2 days must be stale")
	}
	if !strings.Contains(out, `<td class="n">3h ago</td>`) {
		t.Error("fresh item must not be stale")
	}
	out = render(Config{Board: Board{StaleDays: 5}},
		boardItem(t, "W-0002", "title", "old", "status", "active", "updated_at", ago(3*24*time.Hour)))
	if strings.Contains(out, "stale\">") {
		t.Error("stale_days=5 should not mark a 3-day-old item")
	}
}

func TestBoardColumns(t *testing.T) {
	out := render(Config{Board: Board{Columns: []string{"id", "priority"}}},
		boardItem(t, "W-0001", "title", "x", "status", "ready", "priority", "P1", "claimant", "someone"))
	if !strings.Contains(out, "<th>priority</th>") || !strings.Contains(out, "<td>P1</td>") {
		t.Error("configured column missing")
	}
	if strings.Contains(out, "someone") {
		t.Error("unconfigured column rendered")
	}
}

func TestBoardDoneWindow(t *testing.T) {
	out := render(Config{},
		boardItem(t, "W-0001", "title", "recent", "status", "done", "completed_at", ago(24*time.Hour), "result", "merged"),
		boardItem(t, "W-0002", "title", "old", "status", "done", "completed_at", ago(5*24*time.Hour)),
		boardItem(t, "W-0003", "title", "dropped", "status", "cancelled", "completed_at", ago(time.Hour)),
		boardItem(t, "W-0004", "title", "newest", "status", "done", "completed_at", ago(time.Hour)),
	)
	sec := between(t, out, "<details>", "</details>")
	if !strings.Contains(sec, "2 done in the last 3 days") {
		t.Errorf("done summary wrong:\n%s", sec)
	}
	if strings.Contains(sec, "W-0002") || strings.Contains(sec, "W-0003") {
		t.Error("done section must hold only done items inside the window")
	}
	if i4, i1 := strings.Index(sec, "W-0004"), strings.Index(sec, "W-0001"); i4 < 0 || i1 < 0 || i4 > i1 {
		t.Error("done items must be newest first")
	}
	if !strings.Contains(sec, "merged") {
		t.Error("done row should show result")
	}
	out = render(Config{Board: Board{DoneDays: 7}},
		boardItem(t, "W-0002", "title", "old", "status", "done", "completed_at", ago(5*24*time.Hour)))
	if !strings.Contains(out, "W-0002") {
		t.Error("done_days=7 should include a 5-day-old completion")
	}
}

func between(t *testing.T, s, from, to string) string {
	t.Helper()
	i := strings.Index(s, from)
	if i < 0 {
		t.Fatalf("missing %q", from)
	}
	j := strings.Index(s[i:], to)
	if j < 0 {
		t.Fatalf("missing %q after %q", to, from)
	}
	return s[i : i+j+len(to)]
}

func TestBoardShortNameLeadsWithIDAnchor(t *testing.T) {
	cfg := Config{Board: Board{Columns: []string{"id", "title"}}}
	out := render(cfg, boardItem(t, "W-0007", "status", "active", "title", "long title", "short", "看板·造数"))
	want := `<td class="name" id="W-0007"><b>看板·造数</b> <a class="id" href="#W-0007">W-0007</a></td>`
	if !strings.Contains(out, want) {
		t.Fatalf("missing %s in\n%s", want, out)
	}
}
