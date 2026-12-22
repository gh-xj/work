package workcli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/gh-xj/work/internal/appctx"
)

// Batch mode (`new --batch`, `set --batch`) reads one JSON object per line
// (JSONL) from stdin and applies the operations sequentially, so a later
// line may reference an item an earlier line created. A line that fails is
// reported and the rest still run; the exit code is 1 if any line failed.
//
//	new: {"title": "Ship it", "priority": "P1", "labels": ["api"]}
//	set: {"id": "W-0001", "next": "review"}
//	     {"id": "W-0001", "fields": {"next": "review"}}
//	     {"id": "W-0001", "assign": ["label+=cli", "next="], "force": true}
//
// Top-level keys other than the reserved ones (title/id, op, fields,
// assign, force) are fields. Values may be strings, numbers, booleans,
// null (deletes the field) or arrays (replace a list field). The fields
// object is applied after top-level fields and assign entries last, so
// assign can adjust what the others set. Field names within one object
// are applied in sorted order; use assign when order matters.

// maxBatchLine bounds one JSONL line; descriptions can be long, so this is
// far above bufio.Scanner's 64K default. A line over this stops the
// scanner for good (bufio.Scanner cannot resync mid-token), so it is
// recorded as the final result and every later line is silently never
// read — unlike an ordinary per-line failure, which still lets the rest
// of the batch run.
const maxBatchLine = 10 << 20

type batchResult struct {
	Line  int    `json:"line"`
	OK    bool   `json:"ok"`
	ID    string `json:"id,omitempty"`
	Error string `json:"error,omitempty"`
}

// runBatch executes apply for every non-blank stdin line and prints the
// summary. Plain output is one "line N: W-NNNN" per success on stdout,
// one "line N: error: ..." per failure on stderr, then a summary line.
// With --json the whole summary, failures included, is one JSON object.
func (g *CLI) runBatch(command string, apply func(op map[string]any) (string, error)) error {
	results := []batchResult{}
	succeeded := 0
	record := func(line int, id string, err error) {
		if err != nil {
			results = append(results, batchResult{Line: line, Error: err.Error()})
			if !g.JSON {
				fmt.Fprintf(g.stderr(), "line %d: error: %v\n", line, err)
			}
			return
		}
		succeeded++
		results = append(results, batchResult{Line: line, OK: true, ID: id})
		if !g.JSON {
			fmt.Fprintf(g.stdout(), "line %d: %s\n", line, id)
		}
	}

	scanner := bufio.NewScanner(g.stdin())
	scanner.Buffer(make([]byte, 0, 64<<10), maxBatchLine)
	line := 0
	for scanner.Scan() {
		line++
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" {
			continue
		}
		op, err := parseBatchOp(raw)
		var id string
		if err == nil {
			id, err = apply(op)
		}
		record(line, id, err)
	}
	if err := scanner.Err(); err != nil {
		record(line+1, "", fmt.Errorf("reading stdin: %w", err))
	}
	if succeeded > 0 {
		g.refreshBoard()
	}

	failed := len(results) - succeeded
	if g.JSON {
		if err := g.emit(map[string]any{
			"store":     g.Store,
			"command":   command,
			"ok":        failed == 0,
			"total":     len(results),
			"succeeded": succeeded,
			"failed":    failed,
			"results":   results,
		}); err != nil {
			return err
		}
	} else {
		verb := "updated"
		if command == "new" {
			verb = "created"
		}
		if _, err := fmt.Fprintf(g.stdout(), "batch %s: %d %s, %d failed\n", command, succeeded, verb, failed); err != nil {
			return err
		}
	}
	if failed > 0 {
		return appctx.NewExitError(appctx.ExitError, "")
	}
	return nil
}

func parseBatchOp(raw string) (map[string]any, error) {
	if !strings.HasPrefix(raw, "{") {
		return nil, fmt.Errorf("expected a JSON object, one per line")
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var op map[string]any
	if err := dec.Decode(&op); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("invalid JSON: trailing data after the object")
	}
	return op, nil
}

// checkBatchOp validates the optional "op" key, so a set line fed to
// `new --batch` (or the reverse) fails instead of doing something odd.
func checkBatchOp(op map[string]any, command string) error {
	raw, ok := op["op"]
	if !ok {
		return nil
	}
	name, ok := raw.(string)
	if !ok {
		return fmt.Errorf("%q must be a string", "op")
	}
	if name != command {
		return fmt.Errorf("op %q does not match %s --batch", name, command)
	}
	return nil
}

func (g *CLI) batchNew() error {
	return g.runBatch("new", func(op map[string]any) (string, error) {
		if err := checkBatchOp(op, "new"); err != nil {
			return "", err
		}
		if _, ok := op["if_match"]; ok {
			return "", fmt.Errorf("%q is only for set --batch", "if_match")
		}
		if _, ok := op["force"]; ok {
			return "", fmt.Errorf("%q is only for set --batch", "force")
		}
		title, err := batchTitle(op)
		if err != nil {
			return "", err
		}
		assign, err := batchAssignments(op, "title", "op")
		if err != nil {
			return "", err
		}
		it, err := g.store().Create(title, g.write(assign))
		if err != nil {
			return "", err
		}
		return it.ID, nil
	})
}

// batchTitle reads the title, accepting it inside fields as well as at the
// top level, and removes it from fields so it is not applied twice.
func batchTitle(op map[string]any) (string, error) {
	raw, ok := op["title"]
	if fields, isMap := op["fields"].(map[string]any); isMap {
		if nested, has := fields["title"]; has {
			delete(fields, "title")
			// reflect.DeepEqual, not !=: both sides come from json.Unmarshal
			// into any, so either can be a slice or map, which panics on ==.
			if ok && !reflect.DeepEqual(nested, raw) {
				return "", fmt.Errorf("conflicting %q values at the top level and in fields", "title")
			}
			raw, ok = nested, true
		}
	}
	if !ok {
		return "", fmt.Errorf("missing %q", "title")
	}
	title, ok := raw.(string)
	if !ok || strings.TrimSpace(title) == "" {
		return "", fmt.Errorf("%q must be a non-empty string", "title")
	}
	return title, nil
}

func (g *CLI) batchSet(forceAll bool) error {
	return g.runBatch("set", func(op map[string]any) (string, error) {
		if err := checkBatchOp(op, "set"); err != nil {
			return "", err
		}
		raw, ok := op["id"]
		if !ok {
			return "", fmt.Errorf("missing %q", "id")
		}
		id, ok := raw.(string)
		if !ok || strings.TrimSpace(id) == "" {
			return "", fmt.Errorf("%q must be a non-empty string", "id")
		}
		force := forceAll
		if raw, ok := op["force"]; ok {
			b, ok := raw.(bool)
			if !ok {
				return "", fmt.Errorf("%q must be a boolean", "force")
			}
			force = force || b
		}
		var ifMatch *int
		if raw, ok := op["if_match"]; ok {
			n, err := strconv.Atoi(fmt.Sprint(raw))
			if _, isStr := raw.(string); isStr || err != nil || n < 0 {
				return "", fmt.Errorf("%q must be a whole number (the item's rev)", "if_match")
			}
			ifMatch = &n
		}
		assign, err := batchAssignments(op, "id", "op", "force", "if_match")
		if err != nil {
			return "", err
		}
		if len(assign) == 0 {
			return "", fmt.Errorf("no fields to set: add fields or assign")
		}
		w := g.write(assign)
		w.Force = force
		w.IfMatch = ifMatch
		it, err := g.store().Update(id, w, nil)
		if err != nil {
			return "", err
		}
		return it.ID, nil
	})
}

// batchAssignments flattens an operation into the key=value assignments
// Store.Create/Update already understand: top-level fields first, then the
// fields object, then assign (an array of assignment strings, or an object
// treated like fields). Reserved keys are not fields.
func batchAssignments(op map[string]any, reserved ...string) ([]string, error) {
	skip := map[string]bool{"fields": true, "assign": true}
	for _, k := range reserved {
		skip[k] = true
	}
	top := map[string]any{}
	for k, v := range op {
		if !skip[k] {
			top[k] = v
		}
	}
	assign, err := fieldAssignments(top)
	if err != nil {
		return nil, err
	}
	if raw, ok := op["fields"]; ok {
		fields, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%q must be an object of field values", "fields")
		}
		more, err := fieldAssignments(fields)
		if err != nil {
			return nil, err
		}
		assign = append(assign, more...)
	}
	if raw, ok := op["assign"]; ok {
		switch v := raw.(type) {
		case []any:
			for i, entry := range v {
				s, ok := entry.(string)
				if !ok || strings.TrimSpace(s) == "" {
					return nil, fmt.Errorf("assign[%d] must be a non-empty %q string", i, "key=value")
				}
				assign = append(assign, s)
			}
		case map[string]any:
			more, err := fieldAssignments(v)
			if err != nil {
				return nil, err
			}
			assign = append(assign, more...)
		default:
			return nil, fmt.Errorf("%q must be an array of %q strings or an object of field values", "assign", "key=value")
		}
	}
	return assign, nil
}

var batchFieldName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// fieldAssignments converts field values to assignments in sorted key
// order. An array replaces a list field: it is encoded as a clear followed
// by one += per entry, so entries containing commas survive (the plain
// list=a,b form would split them).
func fieldAssignments(fields map[string]any) ([]string, error) {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var assign []string
	for _, key := range keys {
		if !batchFieldName.MatchString(key) {
			return nil, fmt.Errorf("invalid field name %q", key)
		}
		switch v := fields[key].(type) {
		case nil:
			assign = append(assign, key+"=")
		case []any:
			assign = append(assign, key+"=")
			for i, entry := range v {
				s, err := batchScalar(entry)
				if err != nil {
					return nil, fmt.Errorf("%s[%d]: %w", key, i, err)
				}
				assign = append(assign, key+"+="+s)
			}
		default:
			s, err := batchScalar(v)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
			assign = append(assign, key+"="+s)
		}
	}
	return assign, nil
}

func batchScalar(v any) (string, error) {
	switch v := v.(type) {
	case string:
		return v, nil
	case json.Number:
		return v.String(), nil
	case bool:
		return strconv.FormatBool(v), nil
	default:
		return "", fmt.Errorf("expected a string, number, boolean, null or array")
	}
}
