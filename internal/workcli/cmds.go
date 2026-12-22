package workcli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gh-xj/work/internal/appctx"
	"github.com/gh-xj/work/internal/work"
)

type InitCmd struct{}

func (c *InitCmd) Run(g *CLI) error {
	g.noWalk = true
	if err := g.store().Init(); err != nil {
		return err
	}
	if g.JSON {
		return g.emit(map[string]any{"store": g.Store, "initialized": true})
	}
	_, err := fmt.Fprintf(g.stdout(), "initialized %s\n", g.Store)
	return err
}

type NewCmd struct {
	Batch  bool     `help:"read JSONL operations from stdin, one {\"title\": ...} object per line"`
	Title  string   `arg:"" optional:"" help:"item title"`
	Assign []string `arg:"" optional:"" help:"key=value assignments, as for set"`
	Quiet  bool     `short:"q" help:"print only the new id, one line, with or without --json"`
}

func (c *NewCmd) Run(g *CLI) error {
	if c.Batch {
		if c.Title != "" || len(c.Assign) > 0 {
			return appctx.NewExitError(appctx.ExitUsage, "new --batch reads operations from stdin; do not pass a title or assignments")
		}
		return g.batchNew()
	}
	if c.Title == "" {
		return appctx.NewExitError(appctx.ExitUsage, "new requires a title (or --batch to read JSONL from stdin)")
	}
	it, err := g.store().Create(c.Title, g.write(c.Assign))
	if err != nil {
		return err
	}
	if c.Quiet {
		g.refreshBoardOf(g.store())
		_, err := fmt.Fprintln(g.stdout(), it.ID)
		return err
	}
	return g.printItem(g.store(), it, it.ID)
}

type SetCmd struct {
	Batch   bool     `help:"read JSONL operations from stdin, one {\"id\": ...} object per line"`
	ID      string   `arg:"" optional:"" help:"item id"`
	Assign  []string `arg:"" optional:"" help:"key=value (empty value removes), list=a,b, list+=v, list-=v"`
	Force   bool     `help:"write even if someone else holds an unexpired claim"`
	IfMatch *int     `name:"if-match" help:"fail unless the item is still at this rev (the rev field; 0 for a file without one), to avoid overwriting a concurrent change"`
}

func (c *SetCmd) Run(g *CLI) error {
	if c.Batch {
		if c.ID != "" || len(c.Assign) > 0 {
			return appctx.NewExitError(appctx.ExitUsage, "set --batch reads operations from stdin; do not pass an id or assignments")
		}
		if c.IfMatch != nil {
			return appctx.NewExitError(appctx.ExitUsage, `set --batch takes "if_match" per line, not --if-match`)
		}
		return g.batchSet(c.Force)
	}
	if c.ID == "" || len(c.Assign) == 0 {
		return appctx.NewExitError(appctx.ExitUsage, "set requires an id and at least one assignment (or --batch to read JSONL from stdin)")
	}
	w := g.write(c.Assign)
	w.Force = c.Force
	w.IfMatch = c.IfMatch
	st, id, err := g.target(c.ID)
	if err != nil {
		return err
	}
	it, err := st.Update(id, w, nil)
	if err != nil {
		return err
	}
	if c.IfMatch == nil && it.Open() && it.Get("claimant") == "" {
		fmt.Fprintf(g.stderr(), "work: %s has no claimant: use work claim %s [--for 4h] to hold it, or --if-match <rev> to guard concurrent writes\n", it.ID, it.ID)
	}
	return g.printItem(st, it, "")
}

type DoneCmd struct {
	ID       string   `arg:"" help:"item id"`
	Result   []string `arg:"" optional:"" help:"one-line result, stored in result"`
	Evidence []string `help:"proof the work is done (URL, commit, path); repeatable, added to evidence"`
	Force    bool     `help:"write even if someone else holds an unexpired claim"`
}

func (c *DoneCmd) Run(g *CLI) error {
	w := g.write(nil)
	w.Force = c.Force
	w.Evidence = c.Evidence
	st, id, err := g.target(c.ID)
	if err != nil {
		return err
	}
	it, err := st.Done(id, strings.Join(c.Result, " "), w)
	if err != nil {
		return err
	}
	return g.printItem(st, it, "")
}

type ClaimCmd struct {
	ID    string `arg:"" help:"item id"`
	For   string `default:"4h" help:"claim expires after this long (e.g. 4h, 2d); --for 0 never expires"`
	Force bool   `help:"take the claim even if someone else holds it"`
}

func (c *ClaimCmd) Run(g *CLI) error {
	ttl, err := work.ParseDuration(c.For)
	if err != nil || ttl < 0 {
		return fmt.Errorf("--for %q: use a duration like 4h or 2d, or 0 for no expiry", c.For)
	}
	w := g.write(nil)
	w.Force = c.Force
	st, id, err := g.target(c.ID)
	if err != nil {
		return err
	}
	it, renewed, err := st.Claim(id, g.Actor, ttl, w)
	if err != nil {
		return err
	}
	if renewed {
		if until := it.Get("claim_until"); until != "" {
			fmt.Fprintf(g.stderr(), "warning: %s already holds %s; claim renewed until %s\n", g.Actor, c.ID, until)
		} else {
			fmt.Fprintf(g.stderr(), "warning: %s already holds %s; claim renewed with no expiry\n", g.Actor, c.ID)
		}
	}
	return g.printItem(st, it, "")
}

type ReleaseCmd struct {
	ID    string `arg:"" help:"item id"`
	Force bool   `help:"release someone else's claim"`
}

func (c *ReleaseCmd) Run(g *CLI) error {
	w := g.write(nil)
	w.Force = c.Force
	st, id, err := g.target(c.ID)
	if err != nil {
		return err
	}
	it, err := st.Release(id, w)
	if err != nil {
		return err
	}
	return g.printItem(st, it, "")
}

type AskCmd struct {
	ID       string `arg:"" help:"item id"`
	Question string `arg:"" help:"what the person should decide or do, one line"`
	To       string `help:"who is asked; stored in blocked_on" default:"owner"`
	Options  string `help:"answer options separated by |, e.g. \"merge|wait\""`
}

func (c *AskCmd) Run(g *CLI) error {
	var options []string
	for _, o := range strings.Split(c.Options, "|") {
		if o = strings.TrimSpace(o); o != "" {
			options = append(options, o)
		}
	}
	st, id, err := g.target(c.ID)
	if err != nil {
		return err
	}
	it, err := st.Ask(id, c.To, c.Question, options, g.write(nil))
	if err != nil {
		return err
	}
	return g.printItem(st, it, "")
}

type AnswerCmd struct {
	ID     string   `arg:"" help:"item id"`
	Answer []string `arg:"" help:"the answer in the person's words, or an option number"`
}

func (c *AnswerCmd) Run(g *CLI) error {
	st, id, err := g.target(c.ID)
	if err != nil {
		return err
	}
	it, err := st.Answer(id, strings.Join(c.Answer, " "), g.write(nil))
	if err != nil {
		return err
	}
	return g.printItem(st, it, "")
}

// target resolves an id argument: W-0001 is in this store, name:W-0001 in
// the store registered as name under stores: in config.yaml.
func (g *CLI) target(ref string) (*work.Store, string, error) {
	return g.store().Resolve(ref)
}

func (g *CLI) printItem(st *work.Store, it *work.Item, plain string) error {
	g.refreshBoardOf(st)
	keys, err := g.fieldKeys()
	if err != nil {
		return err
	}
	if g.JSON {
		// "id" repeats item.id at the top level so scripts can jq -r .id
		// even when --fields projects the item.
		return g.emit(map[string]any{"store": st.Root(), "id": it.ID, "item": project(it.Map(), keys)})
	}
	if plain != "" {
		_, err := fmt.Fprintln(g.stdout(), plain)
		return err
	}
	name := it.ID
	if sh := it.Get("short"); sh != "" {
		name = sh + "\t" + it.ID
	}
	_, err = fmt.Fprintf(g.stdout(), "%s\t%s\t%s\n", name, it.Status(), it.Get("title"))
	return err
}

type LsCmd struct {
	Where []string `short:"w" help:"filter, repeatable: key=a|b, key=, key!=a, key!=, key~text, key<v, key<=v, key>v, key>=v (quote < and >)"`
	All   bool     `short:"a" help:"include done and cancelled items"`
	Cols  string   `help:"comma-separated columns (default: config columns, else id,status,claimant,title)"`
	From  []string `help:"also read another store, read-only: path/to/.work or name=path; its ids print as name:W-NNNN"`
	Sort  string   `help:"order by keys, e.g. deadline,priority:desc (or --sort=-priority; numbers and dates compare by value; empty values last)"`
	Limit int      `help:"show at most this many items (after sorting)"`
}

func (c *LsCmd) Run(g *CLI) error {
	return g.list(c.Where, c.All, c.Cols, c.From, listOpts{Sort: c.Sort, Limit: c.Limit})
}

// listOpts are the ordering flags ls and view share.
type listOpts struct {
	Sort  string
	Limit int

	Keep    func(*work.Item) bool // when set, only items it accepts are listed
	Overdue func(*work.Item) bool // when set, flags overdue rows (due view)
}

type ViewCmd struct {
	Name  string `arg:"" optional:"" help:"view name; omit to list views"`
	Cols  string `help:"comma-separated columns"`
	Sort  string `help:"order by keys, e.g. deadline,priority:desc (or --sort=-priority)"`
	Limit int    `help:"show at most this many items (after sorting)"`
	Days  *int   `help:"for the due view: include items whose deadline is within this many days (default 7); overdue ones always show"`
}

func (c *ViewCmd) Run(g *CLI) error {
	cfg, err := g.store().Config()
	if err != nil {
		return err
	}
	if c.Name == "" {
		for _, name := range cfg.ViewNames() {
			f, _ := cfg.View(name)
			fmt.Fprintf(g.stdout(), "%s\t%s\n", name, strings.Join(f, " "))
		}
		return nil
	}
	if c.Days != nil && !cfg.IsDueView(c.Name) {
		return appctx.NewExitError(appctx.ExitUsage, "--days only applies to the due view")
	}
	if cfg.IsDueView(c.Name) {
		return g.dueView(c)
	}
	filters, ok := cfg.View(c.Name)
	if !ok {
		return fmt.Errorf("view %q not found: one of %s", c.Name, strings.Join(cfg.ViewNames(), ", "))
	}
	// A view that names a status (or is "all") sees closed items too.
	all := c.Name == "all"
	for _, f := range filters {
		if strings.HasPrefix(f, "status=") {
			all = true
		}
	}
	return g.list(filters, all, c.Cols, nil, listOpts{Sort: c.Sort, Limit: c.Limit})
}

// dueView lists open items whose deadline is overdue or within --days.
func (g *CLI) dueView(c *ViewCmd) error {
	days := 7
	if c.Days != nil {
		days = *c.Days
	}
	if days < 0 {
		return appctx.NewExitError(appctx.ExitUsage, "--days must be 0 or more")
	}
	now := g.store().Now()
	due := func(it *work.Item) bool {
		within, _, ok := work.DueState(it.Get("deadline"), now, days)
		return ok && within
	}
	overdue := func(it *work.Item) bool {
		_, od, _ := work.DueState(it.Get("deadline"), now, days)
		return od
	}
	cols := c.Cols
	if cols == "" {
		cols = "id,status,deadline,title"
	}
	sortBy := c.Sort
	if sortBy == "" {
		sortBy = "deadline"
	}
	return g.list(nil, false, cols, nil, listOpts{Sort: sortBy, Limit: c.Limit, Keep: due, Overdue: overdue})
}

type sourced struct {
	prefix string
	item   *work.Item
}

func (g *CLI) list(where []string, all bool, cols string, from []string, opts listOpts) error {
	st := g.store()
	cfg, err := st.Config()
	if err != nil {
		return err
	}
	filters, err := work.ParseFilters(where)
	if err != nil {
		return err
	}
	items, bad, err := st.Items()
	if err != nil {
		return err
	}
	var rows []sourced
	for _, it := range work.Select(items, filters, !all) {
		rows = append(rows, sourced{item: it})
	}
	if opts.Keep != nil {
		kept := rows[:0]
		for _, r := range rows {
			if opts.Keep(r.item) {
				kept = append(kept, r)
			}
		}
		rows = kept
	}
	for _, spec := range from {
		name, path := storeName(spec)
		if reg, err := st.OtherStore(spec); err == nil {
			name, path = spec, reg.Root()
		}
		other := work.New(path)
		more, moreBad, err := other.Items()
		if err != nil {
			return fmt.Errorf("--from %s: %w", spec, err)
		}
		bad = append(bad, moreBad...)
		for _, it := range work.Select(more, filters, !all) {
			rows = append(rows, sourced{prefix: name + ":", item: it})
		}
	}
	if opts.Limit < 0 {
		return appctx.NewExitError(appctx.ExitUsage, "--limit must be 0 or more")
	}
	if opts.Sort != "" {
		keys, err := work.ParseSort(opts.Sort)
		if err != nil {
			return appctx.NewExitError(appctx.ExitUsage, err.Error())
		}
		work.SortRows(rows, keys, func(r sourced, key string) string {
			if key == "id" {
				return r.prefix + r.item.ID
			}
			return strings.Join(r.item.Doc.List(key), ",")
		})
	}
	if opts.Limit > 0 && len(rows) > opts.Limit {
		rows = rows[:opts.Limit]
	}
	columns := cfg.Columns
	if cols != "" {
		columns = strings.Split(cols, ",")
	}
	if len(columns) == 0 {
		columns = []string{"id", "status", "claimant", "title"}
		for _, r := range rows {
			if r.item.Get("short") != "" {
				columns = append([]string{"short"}, columns...)
				break
			}
		}
	}
	keys, err := g.fieldKeys()
	if err != nil {
		return err
	}
	if g.JSON {
		out := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			m := r.item.Map()
			m["id"] = r.prefix + r.item.ID
			if opts.Overdue != nil {
				m["overdue"] = opts.Overdue(r.item)
			}
			out = append(out, project(m, keys))
		}
		if err := g.emit(map[string]any{"store": g.Store, "items": out}); err != nil {
			return err
		}
		return g.reportBad(bad)
	}
	now := st.Now()
	for _, r := range rows {
		cells := make([]string, len(columns))
		for i, col := range columns {
			col = strings.TrimSpace(col)
			if col == "id" {
				cells[i] = r.prefix + r.item.ID
				continue
			}
			v := strings.Join(r.item.Doc.List(col), ",")
			if v == "" {
				v = "-"
			}
			if col == "claimant" && v != "-" && work.ClaimExpired(r.item, now) {
				v += " (expired)"
			}
			if col == "deadline" && v != "-" && opts.Overdue != nil && opts.Overdue(r.item) {
				v += " (overdue)"
			}
			cells[i] = strings.ReplaceAll(v, "\n", " ")
		}
		fmt.Fprintln(g.stdout(), strings.Join(cells, "\t"))
	}
	return g.reportBad(bad)
}

// storeName splits name=path; without a name it is the directory that holds
// the store (../agentsentinel-epic/.work -> agentsentinel-epic).
func storeName(spec string) (string, string) {
	if i := strings.Index(spec, "="); i > 0 {
		return spec[:i], spec[i+1:]
	}
	abs, err := filepath.Abs(spec)
	if err != nil {
		abs = spec
	}
	base := filepath.Base(abs)
	if base == ".work" {
		base = filepath.Base(filepath.Dir(abs))
	}
	return base, spec
}

type ShowCmd struct {
	ID string `arg:"" help:"item id"`
}

func (c *ShowCmd) Run(g *CLI) error {
	st, id, err := g.target(c.ID)
	if err != nil {
		return err
	}
	it, err := st.Get(id)
	if err != nil {
		return err
	}
	keys, err := g.fieldKeys()
	if err != nil {
		return err
	}
	if g.JSON {
		return g.emit(map[string]any{"store": st.Root(), "item": project(it.Map(), keys)})
	}
	data, err := os.ReadFile(it.Path)
	if err != nil {
		return err
	}
	_, err = g.stdout().Write(data)
	return err
}

type BriefCmd struct {
	ID      string `arg:"" help:"item id"`
	Compact bool   `help:"short form: parents on one line, no raw file (for small contexts)"`
}

func (c *BriefCmd) Run(g *CLI) error {
	st, id, err := g.target(c.ID)
	if err != nil {
		return err
	}
	text, err := work.Brief(st, id, c.Compact)
	if err != nil {
		return err
	}
	if g.JSON {
		return g.emit(map[string]any{"store": st.Root(), "id": c.ID, "brief": text})
	}
	_, err = fmt.Fprint(g.stdout(), text)
	return err
}

type CheckCmd struct {
	Strict bool `help:"treat warnings as errors: exit 1 when anything is reported"`
	Git    bool `help:"also report .work paths that git sees as untracked or modified"`
}

func (c *CheckCmd) Run(g *CLI) error {
	problems, err := g.store().Check()
	if err != nil {
		return err
	}
	forks, err := g.forkProblems()
	if err != nil {
		return err
	}
	problems = append(problems, forks...)
	if c.Git {
		drift, err := g.store().GitDrift()
		if err != nil {
			return err
		}
		problems = append(problems, drift...)
	}
	errors := 0
	for _, p := range problems {
		if !p.Warning || c.Strict {
			errors++
		}
	}
	if g.JSON {
		if err := g.emit(map[string]any{"store": g.Store, "problems": problems, "ok": errors == 0}); err != nil {
			return err
		}
	} else {
		for _, p := range problems {
			level := "error"
			if p.Warning {
				level = "warning"
			}
			msg := p.Message
			if !strings.Contains(msg, filepath.Base(p.Path)) && !strings.HasPrefix(msg, strings.TrimSuffix(filepath.Base(p.Path), ".yaml")+":") {
				msg = p.Path + ": " + msg
			}
			fmt.Fprintf(g.stdout(), "%s: %s\n", level, msg)
		}
		if errors == 0 {
			fmt.Fprintf(g.stdout(), "work check: ok (%d warnings)\n", len(problems))
		}
	}
	if errors > 0 {
		return appctx.NewExitError(appctx.ExitError, fmt.Sprintf("work check: %d errors", errors))
	}
	return nil
}

type MigrateCmd struct {
	DryRun bool `help:"report what would change without writing"`
}

func (c *MigrateCmd) Run(g *CLI) error {
	res, err := g.store().Migrate(c.DryRun)
	if err != nil {
		return err
	}
	if !c.DryRun {
		g.refreshBoard()
	}
	if g.JSON {
		return g.emit(map[string]any{"store": g.Store, "migration": res})
	}
	for _, ch := range res.Changes {
		fmt.Fprintln(g.stdout(), ch)
	}
	verb := "changed"
	if c.DryRun {
		verb = "would change"
	}
	_, err = fmt.Fprintf(g.stdout(), "migrate: %s %d\n", verb, len(res.Changes))
	return err
}

// fieldKeys parses --fields. It needs --json: the plain output has fixed
// columns (see --cols for those).
func (g *CLI) fieldKeys() ([]string, error) {
	if g.Fields == "" {
		return nil, nil
	}
	if !g.JSON {
		return nil, appctx.NewExitError(appctx.ExitUsage, "--fields projects JSON output: add --json (plain output uses --cols)")
	}
	var keys []string
	for _, k := range strings.Split(g.Fields, ",") {
		if k = strings.TrimSpace(k); k != "" {
			keys = append(keys, k)
		}
	}
	return keys, nil
}

// project keeps only keys of m, in the order given; a key the item lacks
// comes out as null so every row has the same shape. No keys means all.
func project(m map[string]any, keys []string) map[string]any {
	if len(keys) == 0 {
		return m
	}
	out := make(map[string]any, len(keys))
	for _, k := range keys {
		out[k] = m[k]
	}
	return out
}

type HistoryCmd struct {
	ID    string `arg:"" help:"item id (name:W-NNNN for a registered store)"`
	Limit int    `help:"show only the most recent n events"`
}

func (c *HistoryCmd) Run(g *CLI) error {
	st, id, err := g.target(c.ID)
	if err != nil {
		return err
	}
	if c.Limit < 0 {
		return appctx.NewExitError(appctx.ExitUsage, "--limit must be 0 or more")
	}
	events, err := st.History(id)
	if err != nil {
		return err
	}
	if len(events) == 0 {
		if _, err := st.Get(id); err != nil {
			return err
		}
	}
	if c.Limit > 0 && len(events) > c.Limit {
		events = events[len(events)-c.Limit:]
	}
	if g.JSON {
		if events == nil {
			events = []work.Event{}
		}
		return g.emit(map[string]any{"store": st.Root(), "id": id, "events": events})
	}
	for _, ev := range events {
		actor := ev.Actor
		if actor == "" {
			actor = "-"
		}
		fmt.Fprintf(g.stdout(), "%s\t%s\t%s\t%s\n", ev.TS, actor, ev.Op, ev.Summary)
	}
	return nil
}

// forkProblems reports a worktree's own .work while the store is shared: an
// error when it holds items the shared store does not know about (a copy
// made before v0.7), and a warning when it is only a stale copy of items the
// shared store already has.
func (g *CLI) forkProblems() ([]work.Problem, error) {
	if g.res == nil || !g.res.Redirected() {
		return nil, nil
	}
	own := filepath.Join(g.res.Worktree, work.DefaultStoreDir)
	ids, err := work.ForkedIDs(own, g.res.Path)
	if err != nil {
		return nil, err
	}
	if len(ids) > 0 {
		msg := fmt.Sprintf("forked store: %s has items %s that are not in the shared store %s; copy them over or delete %s",
			own, strings.Join(ids, ", "), g.res.Path, own)
		return []work.Problem{{Path: own, Message: msg}}, nil
	}
	local, err := work.LocalItemIDs(own)
	if err != nil || len(local) == 0 {
		return nil, err
	}
	msg := fmt.Sprintf("stale store copy: %s has %d items that are also in the shared store %s; delete %s",
		own, len(local), g.res.Path, own)
	return []work.Problem{{Path: own, Message: msg, Warning: true}}, nil
}

type StoresCmd struct{}

func (c *StoresCmd) Run(g *CLI) error {
	infos, err := g.store().Stores()
	if err != nil {
		return err
	}
	if g.JSON {
		return g.emit(map[string]any{"store": g.Store, "stores": infos})
	}
	if len(infos) == 0 {
		fmt.Fprintln(g.stdout(), "no stores registered: add some under stores: in config.yaml")
		return nil
	}
	for _, in := range infos {
		if !in.Exists {
			fmt.Fprintf(g.stdout(), "%s\t%s\t(%s)\n", in.Name, in.Path, in.Error)
			continue
		}
		var counts []string
		for _, st := range work.Statuses {
			if n := in.Status[st]; n > 0 {
				counts = append(counts, fmt.Sprintf("%s=%d", st, n))
			}
		}
		line := fmt.Sprintf("%s\t%s\t%d items\t%s\t%s", in.Name, in.Path, in.Items, strings.Join(counts, " "), in.UpdatedAt)
		if in.Error != "" {
			line += "\t(" + in.Error + ")"
		}
		fmt.Fprintln(g.stdout(), line)
	}
	return nil
}
