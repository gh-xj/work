package work

import (
	"fmt"
	"html"
	"sort"
	"strings"
	"time"
)

// Board defaults, used when config.yaml leaves a key out.
var (
	defaultBoardTitle   = "Work board"
	defaultWaitLabel    = "Waiting on you"
	defaultWaiting      = []string{"blocked_on!="}
	defaultBoardColumns = []string{"id", "title", "status", "claimant", "next", "links"}
)

const (
	defaultStaleDays = 2
	defaultDoneDays  = 3
)

const boardCSS = `:root{--bg:#fbfbfa;--fg:#1f2328;--mute:#6b7280;--line:#e5e7eb;--card:#fff;--warn:#b45309;--warnbg:#fff7ed;--ok:#15803d;--act:#1d4ed8;--bad:#b91c1c}
@media(prefers-color-scheme:dark){:root{--bg:#111315;--fg:#e6e6e6;--mute:#9aa0a6;--line:#2a2e33;--card:#181b1e;--warn:#f59e0b;--warnbg:#2a1f0c;--ok:#4ade80;--act:#7aa2ff;--bad:#f87171}}
body{margin:0;padding:20px 28px;background:var(--bg);color:var(--fg);font:14px/1.5 -apple-system,"PingFang SC",sans-serif}
h1{font-size:18px;margin:0 0 2px} h2{font-size:15px;margin:26px 0 6px} .meta{color:var(--mute);font-size:12px}
.note{margin:4px 0 0} .warnline{color:var(--bad);font-size:12px}
.nums{display:flex;gap:18px;margin:10px 0 0;flex-wrap:wrap}.nums b{font-size:18px;margin-right:4px}
table{border-collapse:collapse;width:100%;background:var(--card);border:1px solid var(--line)}
th,td{text-align:left;padding:6px 10px;border-bottom:1px solid var(--line);vertical-align:top}
th{font-size:12px;color:var(--mute);font-weight:500;white-space:nowrap} tr:last-child td{border-bottom:0}
td.id{white-space:nowrap;font-variant-numeric:tabular-nums;color:var(--mute)} td.name{white-space:nowrap} td.name b{font-weight:600} a.id{color:var(--mute);font-size:.8em;text-decoration:none;font-variant-numeric:tabular-nums} :target{background:#fff6d5} td.n{white-space:nowrap}
.wait table{border-color:var(--warn)} .wait h2{color:var(--warn)} .wait td.ask{background:var(--warnbg)}
.wait ol{margin:4px 0 0;padding-left:20px}
.chip{display:inline-block;padding:0 7px;border-radius:9px;font-size:12px;border:1px solid var(--line);white-space:nowrap}
.s-active{color:var(--act);border-color:var(--act)}.s-blocked{color:var(--bad);border-color:var(--bad)}.s-ready,.s-waiting,.s-watch{color:var(--mute)}.s-done{color:var(--ok);border-color:var(--ok)}
.stale{color:var(--warn)} .mission{margin:0 0 6px;color:var(--mute)} .mission b{color:var(--fg)} .sub{color:var(--mute);font-size:12px}
code{font:12px ui-monospace,Menlo,monospace;background:var(--line);padding:1px 4px;border-radius:3px;word-break:break-all}
a{color:var(--act);word-break:break-all}
details{margin-top:26px} summary{cursor:pointer;color:var(--mute);font-size:12px} .empty{color:var(--mute);padding:8px 0}
`

// RenderBoard renders the store as one static HTML page. Ages are measured
// from now, so the output is deterministic for a given input.
func RenderBoard(cfg Config, items []*Item, now time.Time) []byte {
	b := cfg.Board
	title := orDefault(b.Title, defaultBoardTitle)
	waitLabel := orDefault(b.WaitLabel, defaultWaitLabel)
	columns := b.Columns
	if len(columns) == 0 {
		columns = defaultBoardColumns
	}
	staleDays := b.StaleDays
	if staleDays <= 0 {
		staleDays = defaultStaleDays
	}
	doneDays := b.DoneDays
	if doneDays <= 0 {
		doneDays = defaultDoneDays
	}

	var warnings []string
	parse := func(name string, list, fallback []string) []Filter {
		if len(list) == 0 {
			list = fallback
		}
		f, err := ParseFilters(list)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("board.%s: %v", name, err))
			f, _ = ParseFilters(fallback)
		}
		return f
	}
	waitFilter := parse("waiting", b.Waiting, defaultWaiting)
	cardFilter := parse("card", b.Card, nil)

	stages, err := parseStages(b.Stages)
	if err != nil {
		warnings = append(warnings, fmt.Sprintf("board.%v", err))
		stages = nil
	}

	var open, done []*Item
	for _, it := range items {
		if it.Open() {
			open = append(open, it)
		} else if it.Status() == "done" {
			if t, ok := parseTime(it.Get("completed_at")); ok && now.Sub(t) < time.Duration(doneDays)*24*time.Hour {
				done = append(done, it)
			}
		}
	}

	var waiting []*Item
	for _, it := range open {
		if MatchAll(it, waitFilter) {
			waiting = append(waiting, it)
		}
	}
	sort.SliceStable(waiting, func(i, j int) bool {
		return timeKey(waiting[i].Get("blocked_since")) < timeKey(waiting[j].Get("blocked_since"))
	})

	var w strings.Builder
	w.WriteString(`<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="refresh" content="60">`)
	w.WriteString(`<meta name="viewport" content="width=device-width,initial-scale=1">`)
	fmt.Fprintf(&w, "<title>%s</title><style>%s</style></head><body>\n", esc(title), boardCSS)
	fmt.Fprintf(&w, "<h1>%s</h1>", esc(title))
	if b.Note != "" {
		fmt.Fprintf(&w, `<div class="meta note">%s</div>`, esc(b.Note))
	}
	fmt.Fprintf(&w, `<div class="meta">Generated %s · refreshes every 60 seconds</div>`, esc(now.Format("2006-01-02 15:04 MST")))
	for _, msg := range warnings {
		fmt.Fprintf(&w, `<div class="warnline">%s</div>`, esc(msg))
	}

	// Counts.
	w.WriteString(`<div class="nums">`)
	fmt.Fprintf(&w, "<span><b>%d</b>%s</span>", len(waiting), esc(waitLabel))
	for _, s := range Statuses {
		if !IsOpen(s) {
			continue
		}
		n := 0
		for _, it := range open {
			if it.Status() == s {
				n++
			}
		}
		fmt.Fprintf(&w, "<span><b>%d</b>%s</span>", n, esc(cfg.StatusLabel(s)))
	}
	w.WriteString("</div>\n")

	writeWaiting(&w, cfg, waitLabel, waiting, now)
	if len(stages) > 0 {
		// Stages partition every item, so the groups carry done and
		// cancelled too and the done list would only repeat them.
		writeGroups(&w, cfg, stages, items, cardFilter, columns, staleDays, now)
	} else {
		writeGroups(&w, cfg, stages, open, cardFilter, columns, staleDays, now)
		writeDone(&w, cfg, done, doneDays, now)
	}

	w.WriteString("</body></html>\n")
	return []byte(w.String())
}

func writeWaiting(w *strings.Builder, cfg Config, label string, waiting []*Item, now time.Time) {
	fmt.Fprintf(w, `<section class="wait"><h2>%s (%d)</h2>`, esc(label), len(waiting))
	if len(waiting) == 0 {
		w.WriteString(`<div class="empty">Nothing is waiting.</div></section>` + "\n")
		return
	}
	fmt.Fprintf(w, "<table><tr><th>%s</th><th>%s</th><th>%s</th><th>%s</th><th>%s</th><th>waiting</th></tr>",
		esc(cfg.FieldLabel("id")), esc(cfg.FieldLabel("ask")), esc(cfg.FieldLabel("title")),
		esc(cfg.FieldLabel("blocked_on")), esc(cfg.FieldLabel("claimant")))
	for _, it := range waiting {
		fmt.Fprintf(w, `<tr>%s<td class="ask">%s`, nameCell(it, "w-"), esc(it.Get("ask")))
		if opts := it.Doc.List("ask_options"); len(opts) > 0 {
			w.WriteString("<ol>")
			for _, o := range opts {
				fmt.Fprintf(w, "<li>%s</li>", esc(o))
			}
			w.WriteString("</ol>")
		}
		fmt.Fprintf(w, `</td><td>%s</td><td>%s</td><td>%s</td><td class="n">%s</td></tr>`,
			esc(it.Get("title")), esc(it.Get("blocked_on")), esc(it.Get("claimant")), esc(age(it.Get("blocked_since"), now)))
	}
	w.WriteString("</table></section>\n")
}

type boardGroup struct {
	key  string
	card *Item
	rows []*Item
}

func writeGroups(w *strings.Builder, cfg Config, stages []stageParsed, pop []*Item, cardFilter []Filter, columns []string, staleDays int, now time.Time) {
	fields := cfg.Board.groupFields()
	groupBy := ""
	if len(fields) > 0 {
		groupBy = fields[0]
	}
	// group_by: stage alone lists sections in declaration order.
	byStage := len(stages) > 0 && len(fields) == 1 && fields[0] == StageKey
	stageRank := map[string]int{UnmatchedStage: len(stages)}
	for i, s := range stages {
		stageRank[s.name] = i
	}
	// An item's group key is the first non-empty value among the fields.
	keyOf := func(it *Item) string {
		for _, f := range fields {
			if f == StageKey && len(stages) > 0 {
				name, _ := stageOf(stages, it)
				return name
			}
			if k := strings.Join(it.Doc.List(f), ", "); k != "" {
				return k
			}
		}
		return ""
	}
	only := map[string]bool{}
	for _, k := range cfg.Board.Only {
		only[k] = true
	}

	// Card items: open items matching the card filter. A card heads the
	// group whose key is its id (e.g. group_by: parent) or, failing that,
	// the group it falls into itself (e.g. group_by: area, card: type=epic).
	var cards []*Item
	isCard := map[*Item]bool{}
	if groupBy != "" && len(cardFilter) > 0 {
		for _, it := range pop {
			if it.Open() && MatchAll(it, cardFilter) {
				cards = append(cards, it)
				isCard[it] = true
			}
		}
	}

	groups := map[string]*boardGroup{}
	get := func(k string) *boardGroup {
		g := groups[k]
		if g == nil {
			g = &boardGroup{key: k}
			groups[k] = g
		}
		return g
	}
	for _, it := range pop {
		if !isCard[it] {
			if len(only) > 0 && !only[keyOf(it)] {
				continue
			}
			g := get(keyOf(it))
			g.rows = append(g.rows, it)
		}
	}
	for _, c := range cards {
		if g := groups[c.ID]; g != nil && g.card == nil {
			g.card = c
		}
	}
	for _, c := range cards {
		claimed := false
		for _, g := range groups {
			if g.card == c {
				claimed = true
			}
		}
		if claimed {
			continue
		}
		if len(only) > 0 && !only[keyOf(c)] {
			continue
		}
		if g := get(keyOf(c)); g.card == nil {
			g.card = c
		}
	}

	order := make([]string, 0, len(groups))
	for k := range groups {
		order = append(order, k)
	}
	rank := map[string]int{}
	first := cfg.Board.First
	if len(only) > 0 {
		first = cfg.Board.Only // only fixes the order and wins over first
	}
	for i, k := range first {
		if _, ok := rank[k]; !ok {
			rank[k] = i
		}
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := order[i], order[j]
		ra, aFirst := rank[a]
		rb, bFirst := rank[b]
		switch {
		case aFirst && bFirst:
			return ra < rb
		case aFirst != bFirst:
			return aFirst
		case byStage:
			return stageRank[a] < stageRank[b]
		case (a == "") != (b == ""):
			return b == "" // the ungrouped bucket goes last
		}
		return a < b
	})

	if len(order) == 0 {
		w.WriteString(`<section><h2>Open (0)</h2><div class="empty">No open items.</div></section>` + "\n")
		return
	}
	for _, k := range order {
		g := groups[k]
		sortRows(g.rows)
		heading := "Open"
		if groupBy != "" {
			switch {
			case g.card != nil && g.card.ID == k:
				heading = g.card.Get("title")
			case k == "":
				labels := make([]string, len(fields))
				for i, f := range fields {
					labels[i] = cfg.FieldLabel(f)
				}
				heading = "No " + strings.Join(labels, " / ")
			default:
				heading = k
				for _, f := range fields {
					if l := cfg.ValueLabel(f, k); l != k {
						heading = l
						break
					}
				}
			}
		}
		fmt.Fprintf(w, "<section><h2>%s (%d)</h2>", esc(heading), len(g.rows))
		if c := g.card; c != nil {
			idLink := fmt.Sprintf(`<a class="id" href="#%s">%s</a>`, esc(c.ID), esc(c.ID))
			if sh := c.Get("short"); sh != "" {
				fmt.Fprintf(w, `<p class="mission" id="%s"><b>%s</b> %s · %s`, esc(c.ID), esc(sh), idLink, esc(c.Get("title")))
			} else {
				fmt.Fprintf(w, `<p class="mission" id="%s">%s · <b>%s</b>`, esc(c.ID), idLink, esc(c.Get("title")))
			}
			if d := c.Get("description"); d != "" {
				fmt.Fprintf(w, "<br>%s", strings.ReplaceAll(esc(strings.TrimSpace(d)), "\n", "<br>"))
			}
			if n := c.Get("next"); n != "" {
				fmt.Fprintf(w, "<br>%s: %s", esc(cfg.FieldLabel("next")), esc(n))
			}
			if cl := c.Get("claimant"); cl != "" {
				fmt.Fprintf(w, " · %s: %s", esc(cfg.FieldLabel("claimant")), esc(cl))
			}
			w.WriteString("</p>")
		}
		if len(g.rows) == 0 {
			w.WriteString(`<div class="empty">No open items.</div></section>` + "\n")
			continue
		}
		w.WriteString("<table><tr>")
		for _, col := range columns {
			fmt.Fprintf(w, "<th>%s</th>", esc(cfg.FieldLabel(col)))
		}
		w.WriteString("<th>updated</th></tr>\n")
		for _, it := range g.rows {
			writeRow(w, cfg, stages, it, columns, staleDays, now)
		}
		w.WriteString("</table></section>\n")
	}
}

// sortRows puts active work first, then blocked, then ready, each by
// priority and id.
func sortRows(rows []*Item) {
	rankOf := map[string]int{"active": 0, "blocked": 1, "waiting": 2, "ready": 3, "watch": 4}
	r := func(it *Item) int {
		if v, ok := rankOf[it.Status()]; ok {
			return v
		}
		return 5
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if r(a) != r(b) {
			return r(a) < r(b)
		}
		if pa, pb := a.Get("priority"), b.Get("priority"); pa != pb {
			return pa < pb
		}
		return a.ID < b.ID
	})
}

// nameCell is the first cell of a row: the short name in bold with the id in
// small type, or the id alone. The cell carries the id as its anchor, so
// board.html#W-0001 jumps to the item; prefix keeps a second row of the same
// item (in the waiting section) from reusing the anchor.
func nameCell(it *Item, prefix string) string {
	id := esc(it.ID)
	if sh := it.Get("short"); sh != "" {
		return fmt.Sprintf(`<td class="name" id="%s%s"><b>%s</b> <a class="id" href="#%s%s">%s</a></td>`, prefix, id, esc(sh), prefix, id, id)
	}
	return fmt.Sprintf(`<td class="id" id="%s%s"><a class="id" href="#%s%s">%s</a></td>`, prefix, id, prefix, id, id)
}

func writeRow(w *strings.Builder, cfg Config, stages []stageParsed, it *Item, columns []string, staleDays int, now time.Time) {
	w.WriteString("<tr>")
	for _, col := range columns {
		switch col {
		case "id":
			w.WriteString(nameCell(it, ""))
		case "short":
			// shown with the id
		case "title":
			fmt.Fprintf(w, "<td>%s", esc(it.Get("title")))
			if bo := it.Get("blocked_on"); bo != "" {
				fmt.Fprintf(w, `<div class="sub">%s: %s`, esc(cfg.FieldLabel("blocked_on")), esc(bo))
				if a := age(it.Get("blocked_since"), now); a != "" {
					fmt.Fprintf(w, " (%s)", esc(a))
				}
				w.WriteString("</div>")
			}
			w.WriteString("</td>")
		case "status":
			s := it.Status()
			fmt.Fprintf(w, `<td class="n"><span class="chip s-%s">%s</span></td>`, esc(s), esc(cfg.StatusLabel(s)))
		case StageKey:
			if len(stages) == 0 {
				vals := it.Doc.List(col)
				fmt.Fprintf(w, "<td>%s</td>", esc(strings.Join(vals, ", ")))
				break
			}
			name, _ := stageOf(stages, it)
			fmt.Fprintf(w, "<td>%s</td>", esc(name))
		case "links":
			fmt.Fprintf(w, "<td>%s</td>", linksHTML(it.Doc.List("links")))
		default:
			vals := it.Doc.List(col)
			for i, v := range vals {
				vals[i] = cfg.ValueLabel(col, v)
			}
			fmt.Fprintf(w, "<td>%s</td>", esc(strings.Join(vals, ", ")))
		}
	}
	updated := it.Get("updated_at")
	cls := "n"
	if t, ok := parseTime(updated); ok && now.Sub(t) > time.Duration(staleDays)*24*time.Hour {
		cls += " stale"
	}
	fmt.Fprintf(w, `<td class="%s">%s</td></tr>`+"\n", cls, esc(age(updated, now)))
}

func writeDone(w *strings.Builder, cfg Config, done []*Item, doneDays int, now time.Time) {
	if len(done) == 0 {
		return
	}
	sort.SliceStable(done, func(i, j int) bool {
		return timeKey(done[i].Get("completed_at")) > timeKey(done[j].Get("completed_at"))
	})
	fmt.Fprintf(w, "<details><summary>%d done in the last %d days</summary><table>", len(done), doneDays)
	fmt.Fprintf(w, "<tr><th>%s</th><th>%s</th><th>%s</th><th>%s</th><th>completed</th></tr>",
		esc(cfg.FieldLabel("id")), esc(cfg.FieldLabel("title")), esc(cfg.FieldLabel("result")), esc(cfg.FieldLabel("links")))
	for _, it := range done {
		fmt.Fprintf(w, `<tr>%s<td>%s</td><td>%s</td><td>%s</td><td class="n">%s</td></tr>`+"\n",
			nameCell(it, ""), esc(it.Get("title")), esc(it.Get("result")), linksHTML(it.Doc.List("links")), esc(age(it.Get("completed_at"), now)))
	}
	w.WriteString("</table></details>\n")
}

func linksHTML(links []string) string {
	parts := make([]string, 0, len(links))
	for _, l := range links {
		if strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://") {
			parts = append(parts, fmt.Sprintf(`<a href="%s">%s</a>`, esc(l), esc(l)))
		} else {
			parts = append(parts, "<code>"+esc(l)+"</code>")
		}
	}
	return strings.Join(parts, " ")
}

// age renders how long ago iso was, relative to now ("" when unparsable).
func age(iso string, now time.Time) string {
	t, ok := parseTime(iso)
	if !ok {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < 2*time.Minute:
		return "just now"
	case d < 2*time.Hour:
		return fmt.Sprintf("%dm ago", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd ago", int(d/(24*time.Hour)))
}

func parseTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// timeKey sorts unparsable or missing times after every real one.
func timeKey(s string) int64 {
	if t, ok := parseTime(s); ok {
		return t.UnixNano()
	}
	return 1<<63 - 1
}

func esc(s string) string { return html.EscapeString(s) }

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
