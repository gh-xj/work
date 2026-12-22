package work

import (
	"fmt"
	"os"
	"strings"
)

// Brief renders an item as a self-contained Markdown hand-off for an agent
// or a person: the item file verbatim, its parent chain (title, status,
// next, description) and its open children. Nothing is summarised, so the
// reader gets the same facts the store holds.
//
// compact trims it for a small context window: parents shrink to one line
// each (title, status, next), the item's own description replaces the raw
// file, and the file path is named instead of quoted.
func Brief(s *Store, id string, compact bool) (string, error) {
	it, err := s.Get(id)
	if err != nil {
		return "", err
	}
	cfg, err := s.Config()
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(it.Path)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if sh := it.Get("short"); sh != "" {
		fmt.Fprintf(&b, "# %s (%s) %s\n\n", sh, it.ID, it.Get("title"))
	} else {
		fmt.Fprintf(&b, "# %s %s\n\n", it.ID, it.Get("title"))
	}
	fmt.Fprintf(&b, "Status: %s", cfg.StatusLabel(it.Status()))
	if c := it.Get("claimant"); c != "" {
		fmt.Fprintf(&b, " · claimant: %s", c)
	}
	if w := it.Get("blocked_on"); w != "" {
		fmt.Fprintf(&b, " · waiting on: %s", w)
	}
	b.WriteString("\n\n")
	if next := it.Get("next"); next != "" {
		fmt.Fprintf(&b, "Next: %s\n\n", next)
	}
	if ask := it.Get("ask"); ask != "" {
		fmt.Fprintf(&b, "Open question: %s\n", ask)
		for i, o := range it.Doc.List("ask_options") {
			fmt.Fprintf(&b, "  %d. %s\n", i+1, o)
		}
		b.WriteString("\n")
	}

	seen := map[string]bool{it.ID: true}
	parent := it.Get("parent")
	var chain []*Item
	for parent != "" && !seen[parent] {
		seen[parent] = true
		p, err := s.Get(parent)
		if err != nil {
			fmt.Fprintf(&b, "Parent %s: not found\n\n", parent)
			break
		}
		chain = append(chain, p)
		parent = p.Get("parent")
	}
	if len(chain) > 0 {
		b.WriteString("## Context\n\n")
		for _, p := range chain {
			if compact {
				fmt.Fprintf(&b, "- %s %s (%s)", p.ID, p.Get("title"), cfg.StatusLabel(p.Status()))
				if n := p.Get("next"); n != "" {
					fmt.Fprintf(&b, " · next: %s", n)
				}
				b.WriteString("\n")
				continue
			}
			fmt.Fprintf(&b, "### %s %s (%s)\n\n", p.ID, p.Get("title"), cfg.StatusLabel(p.Status()))
			if n := p.Get("next"); n != "" {
				fmt.Fprintf(&b, "Next: %s\n\n", n)
			}
			if d := strings.TrimSpace(p.Get("description")); d != "" {
				b.WriteString(d + "\n\n")
			}
		}
		if compact {
			b.WriteString("\n")
		}
	}

	items, _, err := s.Items()
	if err == nil {
		var kids []*Item
		for _, x := range items {
			if x.Get("parent") == it.ID && x.Open() {
				kids = append(kids, x)
			}
		}
		if len(kids) > 0 {
			b.WriteString("## Open children\n\n")
			for _, k := range kids {
				fmt.Fprintf(&b, "- %s %s (%s)", k.ID, k.Get("title"), cfg.StatusLabel(k.Status()))
				if c := k.Get("claimant"); c != "" {
					fmt.Fprintf(&b, " · %s", c)
				}
				b.WriteString("\n")
			}
			b.WriteString("\n")
		}
	}

	if links := it.Doc.List("links"); len(links) > 0 {
		b.WriteString("## Links\n\n")
		for _, l := range links {
			fmt.Fprintf(&b, "- %s%s\n", l, s.describeRef(l, cfg))
		}
		b.WriteString("\n")
	}
	if compact {
		if d := strings.TrimSpace(it.Get("description")); d != "" {
			b.WriteString("## Description\n\n" + d + "\n\n")
		}
		for _, k := range []string{"priority", "deadline", "next_run", "result"} {
			if v := it.Get(k); v != "" {
				fmt.Fprintf(&b, "%s: %s\n", k, v)
			}
		}
		fmt.Fprintf(&b, "\nFile: %s\n", it.Path)
		return b.String(), nil
	}
	fmt.Fprintf(&b, "## Item file (%s)\n\n```yaml\n%s", it.Path, raw)
	if !strings.HasSuffix(string(raw), "\n") {
		b.WriteString("\n")
	}
	b.WriteString("```\n")
	return b.String(), nil
}

// describeRef adds " — title (status)" to a cross-store link that resolves.
func (s *Store) describeRef(link string, cfg Config) string {
	name, id, ok := ParseRef(link)
	if !ok {
		return ""
	}
	other, err := s.OtherStore(name)
	if err != nil {
		return ""
	}
	it, err := other.Get(id)
	if err != nil {
		return " (not found)"
	}
	ocfg, err := other.Config()
	if err != nil {
		ocfg = cfg
	}
	return fmt.Sprintf(" — %s (%s)", it.Get("title"), ocfg.StatusLabel(it.Status()))
}
