package work

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Field types a store can declare in config.yaml.
const (
	TypeLine   = "line"   // one line of text
	TypeText   = "text"   // free text, newlines allowed
	TypeEnum   = "enum"   // one of Values
	TypeList   = "list"   // list of one-line strings
	TypeRef    = "ref"    // id of another item in this store
	TypeTime   = "time"   // RFC 3339 timestamp
	TypeDate   = "date"   // calendar date, YYYY-MM-DD
	TypeNumber = "number" // integer or decimal
)

// Field declares one key of a work item.
type Field struct {
	Type     string            `yaml:"type"`
	Values   []string          `yaml:"values,omitempty"`
	Labels   map[string]string `yaml:"labels,omitempty"` // display names of enum values
	Label    string            `yaml:"label,omitempty"`  // display name of the field
	Required bool              `yaml:"required,omitempty"`
	Width    int               `yaml:"width,omitempty"`   // most display columns a line value may take (CJK counts 2)
	Pattern  string            `yaml:"pattern,omitempty"` // regular expression a non-empty value must match
	Fixed    bool              `yaml:"fixed,omitempty"`   // once set, changing or removing it needs --force
}

// Rule says: an item matching When must also match Require.
type Rule struct {
	When    []string `yaml:"when"`
	Require []string `yaml:"require"`
	Message string   `yaml:"message,omitempty"`
	// Severity is error (the default: a write that breaks the rule fails and
	// check reports an error) or warn (check reports a warning; writes pass).
	Severity string `yaml:"severity,omitempty"`
}

// Warn reports whether the rule only warns.
func (r Rule) Warn() bool { return r.Severity == "warn" }

// Stage is one entry of board.stages: an item whose fields satisfy every
// When filter is in stage Name. No When matches everything.
type Stage struct {
	Name string   `yaml:"name"`
	When []string `yaml:"when"`
}

// Board configures `work board`.
type Board struct {
	Title         string    `yaml:"title,omitempty"`
	Note          string    `yaml:"note,omitempty"`
	Waiting       []string  `yaml:"waiting,omitempty"`       // filter for the top section
	WaitLabel     string    `yaml:"waiting_label,omitempty"` // its heading
	GroupBy       string    `yaml:"-"`                       // group_by as one field name (the first when it is a list)
	GroupByFields []string  `yaml:"-"`                       // group_by as a fallback list; empty means just GroupBy
	GroupByNode   yaml.Node `yaml:"group_by,omitempty"`      // raw group_by: a field name or a list of them
	Stages        []Stage   `yaml:"stages,omitempty"`        // derived, display-only stage: first matching entry wins
	Only          []string  `yaml:"only,omitempty"`          // render only these groups, in this order
	Card          []string  `yaml:"card,omitempty"`          // filter: an open item shown as its group's header
	First         []string  `yaml:"first,omitempty"`         // group keys shown before the rest
	Columns       []string  `yaml:"columns,omitempty"`
	StaleDays     int       `yaml:"stale_days,omitempty"`
	DoneDays      int       `yaml:"done_days,omitempty"`
	Out           string    `yaml:"out,omitempty"`  // relative to the store; default board.html
	Auto          bool      `yaml:"auto,omitempty"` // re-render after every write command
}

// CheckConfig switches on `work check` validations that need no per-item
// rule. Every zero value leaves its check off.
type CheckConfig struct {
	StaleReadyDays   int    `yaml:"stale_ready_days,omitempty"`   // warn on a ready item not updated for this long
	StaleActiveDays  int    `yaml:"stale_active_days,omitempty"`  // same for active
	StaleBlockedDays int    `yaml:"stale_blocked_days,omitempty"` // same for blocked
	Pairing          string `yaml:"pairing,omitempty"`            // warn: items and spaces/W-NNNN directories must pair up
	SpacesDir        string `yaml:"spaces_dir,omitempty"`         // relative to the store; default spaces
	Actor            string `yaml:"actor,omitempty"`              // warn: audit events.jsonl for writes with no actor
}

// Config is .work/config.yaml. Keys it does not know (such as the counters
// older versions kept) are ignored.
type Config struct {
	Version int    `yaml:"version"`
	Scope   string `yaml:"store_scope,omitempty"` // repo (default) | worktree; see ResolveStore
	// RequireActor makes Create and Update reject a write with no actor.
	RequireActor bool                `yaml:"require_actor,omitempty"`
	Check        CheckConfig         `yaml:"check,omitempty"` // optional drift checks, all warning-only
	Fields       map[string]Field    `yaml:"fields,omitempty"`
	Statuses     map[string]string   `yaml:"statuses,omitempty"` // display names
	Rules        []Rule              `yaml:"rules,omitempty"`
	Views        map[string][]string `yaml:"views,omitempty"`
	Columns      []string            `yaml:"columns,omitempty"` // default `work ls` columns
	Board        Board               `yaml:"board,omitempty"`
	Stores       map[string]string   `yaml:"stores,omitempty"` // other stores by name: links and ids may say name:W-NNNN
}

// Statuses are the seven fixed work states. waiting (parked on something
// outside, with no one to ask) and watch (kept in sight, nothing to do yet)
// are open states like blocked; v0.5.0 had only the other five.
var Statuses = []string{"ready", "active", "blocked", "waiting", "watch", "done", "cancelled"}

// IsOpen reports whether status is neither done nor cancelled.
func IsOpen(status string) bool {
	return status != "done" && status != "cancelled"
}

// coreFields are the keys every store understands.
var coreFields = map[string]Field{
	"title":       {Type: TypeLine, Required: true},
	"short":       {Type: TypeLine}, // a few-word name shown before the id; a store may require it
	"description": {Type: TypeText},
	"status":      {Type: TypeEnum, Values: Statuses, Required: true},
	"priority":    {Type: TypeLine},
	"area":        {Type: TypeLine},
	"type":        {Type: TypeLine},
	"labels":      {Type: TypeList},
	"parent":      {Type: TypeRef},
	"claimant":    {Type: TypeLine},
	"claim_until": {Type: TypeTime},
	"next":        {Type: TypeLine},
	"blocked_on":  {Type: TypeLine},
	"ask":         {Type: TypeLine},
	"ask_options": {Type: TypeList},
	"result":      {Type: TypeLine},
	"links":       {Type: TypeList},
	"deadline":    {Type: TypeDate}, // when it is due; `work view due` reads it
	"evidence":    {Type: TypeList}, // what shows the work is done: URLs, commit ids, file paths
	"next_run":    {Type: TypeTime}, // when a recurring or scheduled item should next be picked up
}

// softCore are core fields added after v0.5.0. A store that already
// declared one of these keys with another type keeps that type, so older
// stores still pass `check` unchanged.
var softCore = map[string]bool{"evidence": true, "next_run": true, "deadline": true}

// managedFields are written by the CLI only; `set` refuses them.
var managedFields = map[string]bool{
	"schema_version": true, "id": true, "created_at": true, "updated_at": true, "updated_by": true,
	"completed_at": true, "blocked_since": true, "answers": true, "pre_claim_status": true, "rev": true,
}

// listAliases lets `link+=x` and `label+=x` stand for links and labels.
var listAliases = map[string]string{"link": "links", "label": "labels"}

// DueView is the built-in view of open items due soon or overdue. It is
// computed from `deadline` and the clock, so it is not in BuiltinViews; a
// view named due in config.yaml replaces it.
const DueView = "due"

// BuiltinViews are the views every store has; config.yaml may add more.
var BuiltinViews = map[string][]string{
	"ready":   {"status=ready"},
	"active":  {"status=active"},
	"blocked": {"status=blocked"},
	"waiting": {"status=waiting"},
	"watch":   {"status=watch"},
	"done":    {"status=done"},
	"all":     {},
}

// LoadConfig reads config.yaml. A missing file is ErrNotInitialized.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, fmt.Errorf("%w: %s", ErrNotInitialized, path)
		}
		return Config{}, err
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if err := cfg.Board.resolveGroupBy(); err != nil {
		return Config{}, err
	}
	return cfg, cfg.validate()
}

func (c Config) validate() error {
	for name, v := range map[string]string{"check.pairing": c.Check.Pairing, "check.actor": c.Check.Actor} {
		if v != "" && v != "warn" && v != "off" {
			return fmt.Errorf("config.yaml: %s %q must be warn or off", name, v)
		}
	}
	if c.Check.StaleReadyDays < 0 || c.Check.StaleActiveDays < 0 || c.Check.StaleBlockedDays < 0 {
		return fmt.Errorf("config.yaml: check.stale_*_days must be 0 or more")
	}
	if c.Scope != "" && c.Scope != ScopeRepo && c.Scope != ScopeWorktree {
		return fmt.Errorf("config.yaml: store_scope %q must be %s or %s", c.Scope, ScopeRepo, ScopeWorktree)
	}
	for name, f := range c.Fields {
		if managedFields[name] {
			return fmt.Errorf("config.yaml: field %s is managed by work and cannot be declared", name)
		}
		if core, ok := coreFields[name]; ok && f.Type != "" && f.Type != core.Type && !softCore[name] && !(name == "status" && f.Type == TypeEnum) {
			return fmt.Errorf("config.yaml: field %s is a core %s field", name, core.Type)
		}
		if f.Pattern != "" {
			if _, err := regexp.Compile(f.Pattern); err != nil {
				return fmt.Errorf("config.yaml: field %s pattern: %w", name, err)
			}
		}
		switch f.Type {
		case TypeLine, TypeText, TypeList, TypeRef, TypeTime, TypeDate, TypeNumber:
		case TypeEnum:
			if len(f.Values) == 0 && name != "status" {
				return fmt.Errorf("config.yaml: enum field %s needs values", name)
			}
		case "":
			if _, ok := coreFields[name]; !ok {
				return fmt.Errorf("config.yaml: field %s needs a type (line, text, enum, list, ref, time, date, number)", name)
			}
		default:
			return fmt.Errorf("config.yaml: field %s has unknown type %q", name, f.Type)
		}
	}
	if f, ok := c.Fields["status"]; ok && len(f.Values) > 0 {
		return errors.New("config.yaml: the seven statuses are fixed; use statuses: for display names")
	}
	if err := c.validateStores(); err != nil {
		return err
	}
	for i, r := range c.Rules {
		if r.Severity != "" && r.Severity != "warn" && r.Severity != "error" {
			return fmt.Errorf("config.yaml: rules[%d]: severity %q must be warn or error", i, r.Severity)
		}
		if _, err := ParseFilters(append(append([]string{}, r.When...), r.Require...)); err != nil {
			return fmt.Errorf("config.yaml: rules[%d]: %w", i, err)
		}
	}
	for name, v := range c.Views {
		if _, err := ParseFilters(v); err != nil {
			return fmt.Errorf("config.yaml: views.%s: %w", name, err)
		}
	}
	return nil
}

// Field returns the declaration of key: core fields merged with config.
func (c Config) Field(key string) (Field, bool) {
	core, isCore := coreFields[key]
	decl, isDecl := c.Fields[key]
	switch {
	case isCore && isDecl:
		if decl.Type == "" {
			decl.Type = core.Type
		}
		if key == "status" {
			decl.Values = Statuses
		}
		decl.Required = decl.Required || core.Required
		return decl, true
	case isCore:
		return core, true
	case isDecl:
		return decl, true
	}
	return Field{}, false
}

// FieldNames lists every key `set` accepts, sorted.
func (c Config) FieldNames() []string {
	seen := map[string]bool{}
	for k := range coreFields {
		seen[k] = true
	}
	for k := range c.Fields {
		seen[k] = true
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// View returns the filter of a named view.
func (c Config) View(name string) ([]string, bool) {
	if v, ok := c.Views[name]; ok {
		return v, true
	}
	v, ok := BuiltinViews[name]
	return v, ok
}

// IsDueView reports whether name runs the built-in due view.
func (c Config) IsDueView(name string) bool {
	_, custom := c.Views[name]
	return name == DueView && !custom
}

// ViewNames lists built-in and configured views.
func (c Config) ViewNames() []string {
	seen := map[string]bool{}
	for k := range BuiltinViews {
		seen[k] = true
	}
	for k := range c.Views {
		seen[k] = true
	}
	seen[DueView] = true
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// StatusLabel returns the display name of a status.
func (c Config) StatusLabel(s string) string {
	if l := c.Statuses[s]; l != "" {
		return l
	}
	return s
}

// ValueLabel returns the display name of value in an enum field.
func (c Config) ValueLabel(field, value string) string {
	if field == "status" {
		return c.StatusLabel(value)
	}
	if f, ok := c.Field(field); ok {
		if l := f.Labels[value]; l != "" {
			return l
		}
	}
	return value
}

// FieldLabel returns the display name of a field.
func (c Config) FieldLabel(field string) string {
	if f, ok := c.Fields[field]; ok && f.Label != "" {
		return f.Label
	}
	return strings.ReplaceAll(field, "_", " ")
}
