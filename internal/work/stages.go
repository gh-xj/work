package work

import (
	"errors"
	"fmt"

	"gopkg.in/yaml.v3"
)

// StageKey is the virtual field board.stages defines. It exists only while
// the board renders: it is never written to an item and no command other than
// the board (and the two checks below) sees it.
const StageKey = "stage"

// UnmatchedStage is the bucket for an item that matches no stage.
const UnmatchedStage = "unmatched"

// resolveGroupBy reads group_by, which is a field name or a list of them.
func (b *Board) resolveGroupBy() error {
	n := b.GroupByNode
	bad := errors.New("config.yaml: board.group_by must be a field name or a list of field names")
	switch n.Kind {
	case 0:
		return nil
	case yaml.ScalarNode:
		b.GroupBy = n.Value
		b.GroupByFields = nil
	case yaml.SequenceNode:
		var list []string
		for _, c := range n.Content {
			if c.Kind != yaml.ScalarNode || c.Value == "" {
				return bad
			}
			list = append(list, c.Value)
		}
		b.GroupByFields = list
		if len(list) > 0 {
			b.GroupBy = list[0]
		}
	default:
		return bad
	}
	return nil
}

// groupFields is the fields an item's group key is taken from, in order.
func (b Board) groupFields() []string {
	if len(b.GroupByFields) > 0 {
		return b.GroupByFields
	}
	if b.GroupBy != "" {
		return []string{b.GroupBy}
	}
	return nil
}

// stageParsed is a Stage with its filters parsed.
type stageParsed struct {
	name    string
	filters []Filter
}

func parseStages(stages []Stage) ([]stageParsed, error) {
	out := make([]stageParsed, 0, len(stages))
	seen := map[string]bool{}
	for i, s := range stages {
		if s.Name == "" {
			return nil, fmt.Errorf("stages[%d]: name is required", i)
		}
		if s.Name == UnmatchedStage {
			return nil, fmt.Errorf("stages[%d]: %q is reserved for items no stage matches", i, UnmatchedStage)
		}
		if seen[s.Name] {
			return nil, fmt.Errorf("stages[%d]: duplicate stage name %q", i, s.Name)
		}
		seen[s.Name] = true
		f, err := ParseFilters(s.When)
		if err != nil {
			return nil, fmt.Errorf("stages[%d] (%s): %w", i, s.Name, err)
		}
		out = append(out, stageParsed{name: s.Name, filters: f})
	}
	return out, nil
}

// stageOf returns the name of the first stage the item satisfies, or
// UnmatchedStage when it satisfies none.
func stageOf(stages []stageParsed, it *Item) (string, bool) {
	for _, s := range stages {
		if MatchAll(it, s.filters) {
			return s.name, true
		}
	}
	return UnmatchedStage, false
}

// StageError reports why board.stages cannot work: a stage field declared in
// fields: as well, a bad filter, an empty or duplicate name. It is nil when no
// stages are declared. Loading a config never fails on it; only `work check`
// and `work board` do.
func (c Config) StageError() error {
	if len(c.Board.Stages) == 0 {
		return nil
	}
	if _, ok := c.Fields[StageKey]; ok {
		return errors.New("config.yaml: fields.stage and board.stages both define stage; remove one")
	}
	if _, err := parseStages(c.Board.Stages); err != nil {
		return fmt.Errorf("config.yaml: board.%w", err)
	}
	return nil
}

// UnmatchedCount is how many items (any status) match no declared stage; 0
// when no stages are declared.
func (c Config) UnmatchedCount(items []*Item) int {
	stages, err := parseStages(c.Board.Stages)
	if err != nil || len(stages) == 0 {
		return 0
	}
	n := 0
	for _, it := range items {
		if _, ok := stageOf(stages, it); !ok {
			n++
		}
	}
	return n
}
