package work

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Doc is one YAML record file held as text plus its parsed node tree. Edits
// replace only the lines of the top-level keys they touch, so keys the CLI
// does not know, their order, comments and formatting survive a write
// byte for byte.
type Doc struct {
	lines   []string // source lines, without trailing newline
	root    *yaml.Node
	compact bool // block sequences written at the key's indent ("key:\n- a")
	edits   map[string]*yaml.Node
	deleted map[string]bool
	added   []string
}

// ParseDoc parses a record file. The file must hold one top-level mapping.
func ParseDoc(data []byte) (*Doc, error) {
	var file yaml.Node
	if err := yaml.Unmarshal(data, &file); err != nil {
		return nil, err
	}
	d := &Doc{edits: map[string]*yaml.Node{}, deleted: map[string]bool{}}
	text := strings.TrimSuffix(string(data), "\n")
	if text != "" {
		d.lines = strings.Split(text, "\n")
	}
	switch {
	case file.Kind == 0:
		d.root = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		d.compact = true
	case file.Kind == yaml.DocumentNode && len(file.Content) == 1 && file.Content[0].Kind == yaml.MappingNode:
		d.root = file.Content[0]
		if d.root.Style&yaml.FlowStyle != 0 {
			return nil, errors.New("flow-style mapping at the top level is not supported")
		}
		d.compact = detectCompact(d.lines)
	default:
		return nil, errors.New("record must be a YAML mapping")
	}
	return d, nil
}

// NewDoc returns an empty record that writes block sequences compactly.
func NewDoc() *Doc {
	d, _ := ParseDoc(nil)
	return d
}

func detectCompact(lines []string) bool {
	for i := 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "- ") || lines[i] == "-" {
			return true
		}
		if strings.HasPrefix(lines[i], " ") && strings.HasPrefix(strings.TrimLeft(lines[i], " "), "- ") {
			return false
		}
	}
	return true
}

// Keys returns the top-level keys in file order.
func (d *Doc) Keys() []string {
	keys := make([]string, 0, len(d.root.Content)/2)
	for i := 0; i+1 < len(d.root.Content); i += 2 {
		keys = append(keys, d.root.Content[i].Value)
	}
	return keys
}

func (d *Doc) index(key string) int {
	for i := 0; i+1 < len(d.root.Content); i += 2 {
		if d.root.Content[i].Value == key {
			return i
		}
	}
	return -1
}

// Node returns the value node for key, or nil.
func (d *Doc) Node(key string) *yaml.Node {
	if i := d.index(key); i >= 0 {
		return d.root.Content[i+1]
	}
	return nil
}

// Has reports whether key is present with a non-null value.
func (d *Doc) Has(key string) bool {
	n := d.Node(key)
	return n != nil && !(n.Kind == yaml.ScalarNode && n.ShortTag() == "!!null")
}

// Get returns the scalar text of key ("" when absent, null or not a scalar).
func (d *Doc) Get(key string) string {
	n := d.Node(key)
	if n == nil || n.Kind != yaml.ScalarNode || n.ShortTag() == "!!null" {
		return ""
	}
	return n.Value
}

// List returns key as a list of strings. A scalar reads as a one-element list.
func (d *Doc) List(key string) []string {
	n := d.Node(key)
	if n == nil {
		return nil
	}
	switch n.Kind {
	case yaml.SequenceNode:
		out := make([]string, 0, len(n.Content))
		for _, c := range n.Content {
			out = append(out, nodeText(c))
		}
		return out
	case yaml.ScalarNode:
		if n.ShortTag() == "!!null" || n.Value == "" {
			return nil
		}
		return []string{n.Value}
	}
	return []string{nodeText(n)}
}

func nodeText(n *yaml.Node) string {
	if n.Kind == yaml.ScalarNode {
		return n.Value
	}
	out, err := yaml.Marshal(n)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Set stores a string. Text with a newline is written as a literal block.
func (d *Doc) Set(key, value string) {
	d.SetNode(key, strNode(value))
}

// yaml11Bools are plain words YAML 1.1 readers (Ruby, PyYAML) take as
// booleans; they are quoted so every reader sees the string.
var yaml11Bools = map[string]bool{"y": true, "n": true, "yes": true, "no": true, "on": true, "off": true}

func strNode(value string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
	switch {
	case strings.Contains(value, "\n"):
		n.Style = yaml.LiteralStyle
	case yaml11Bools[strings.ToLower(value)]:
		n.Style = yaml.DoubleQuotedStyle
	}
	return n
}

// SetStamp stores a timestamp unquoted, so YAML readers see a timestamp.
func (d *Doc) SetStamp(key, value string) {
	d.SetNode(key, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!timestamp", Value: value})
}

// SetInt stores an integer.
func (d *Doc) SetInt(key string, value int) {
	d.SetNode(key, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(value)})
}

// SetList stores a list of strings; an empty list deletes the key.
func (d *Doc) SetList(key string, values []string) {
	if len(values) == 0 {
		d.Delete(key)
		return
	}
	// Entries already in the list keep their node, so their quoting stays.
	old := map[string]*yaml.Node{}
	if prev := d.Node(key); prev != nil && prev.Kind == yaml.SequenceNode {
		for _, c := range prev.Content {
			if c.Kind == yaml.ScalarNode {
				old[c.Value] = c
			}
		}
	}
	n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	if prev := d.Node(key); prev != nil && prev.Kind == yaml.SequenceNode {
		n.Style = prev.Style
	}
	for _, v := range values {
		if c, ok := old[v]; ok {
			n.Content = append(n.Content, c)
			continue
		}
		n.Content = append(n.Content, strNode(v))
	}
	d.SetNode(key, n)
}

// SetNode stores an arbitrary value node, keeping the key's place and
// comments when it already exists.
func (d *Doc) SetNode(key string, value *yaml.Node) {
	if i := d.index(key); i >= 0 {
		old := d.root.Content[i+1]
		value.LineComment = old.LineComment
		d.root.Content[i+1] = value
		if !d.isAdded(key) {
			d.edits[key] = value
		}
		return
	}
	k := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
	pos := insertPosition(d.Keys(), key)
	content := make([]*yaml.Node, 0, len(d.root.Content)+2)
	content = append(content, d.root.Content[:pos*2]...)
	content = append(content, k, value)
	content = append(content, d.root.Content[pos*2:]...)
	d.root.Content = content
	if d.deleted[key] {
		// Deleted then set again: an edit of the original line, not a new key.
		delete(d.deleted, key)
		d.edits[key] = value
		return
	}
	d.added = append(d.added, key)
}

func (d *Doc) isAdded(key string) bool {
	for _, k := range d.added {
		if k == key {
			return true
		}
	}
	return false
}

// Delete removes key if present.
func (d *Doc) Delete(key string) {
	i := d.index(key)
	if i < 0 {
		return
	}
	d.root.Content = append(d.root.Content[:i], d.root.Content[i+2:]...)
	if d.isAdded(key) {
		for j, k := range d.added {
			if k == key {
				d.added = append(d.added[:j], d.added[j+1:]...)
				break
			}
		}
		return
	}
	delete(d.edits, key)
	d.deleted[key] = true
}

// keyOrder is where new keys go relative to keys already in the file. Keys
// not listed go before the trailing timestamps.
var keyOrder = []string{
	"schema_version", "id", "short", "title", "type", "kind", "epic", "parent", "status", "priority", "area",
	"claimant", "claim_until", "pre_claim_status", "next", "gate", "eta", "blocked_on", "blocked_since", "ask", "ask_options",
	"result", "links", "labels", "description", "answers", "rev",
	"created_at", "updated_at", "updated_by", "completed_at",
}

func orderOf(key string) int {
	for i, k := range keyOrder {
		if k == key {
			return i
		}
	}
	return -1
}

// insertPosition returns the pair index the new key goes before.
func insertPosition(keys []string, key string) int {
	rank := orderOf(key)
	if rank < 0 {
		rank = orderOf("created_at")
	}
	// Right after the last existing key that ranks before it.
	pos := -1
	for i, k := range keys {
		if r := orderOf(k); r >= 0 && r < rank {
			pos = i
		}
	}
	if pos >= 0 {
		return pos + 1
	}
	for i, k := range keys {
		if r := orderOf(k); r >= 0 && r > rank {
			return i
		}
	}
	return len(keys)
}

// Bytes renders the record. Untouched keys keep their original lines.
func (d *Doc) Bytes() ([]byte, error) {
	if len(d.lines) == 0 {
		return d.renderAll()
	}
	// Line spans of the original top-level keys, before this Doc's edits.
	type span struct{ start, end int } // 0-based, end exclusive
	orig, err := originalSpans(d.lines)
	if err != nil {
		return nil, err
	}
	spans := map[string]span{}
	for _, s := range orig {
		spans[s.key] = span{s.start, s.end}
	}
	replace := map[int][]string{} // start line -> replacement (nil = delete)
	skip := map[int]int{}         // start line -> end line
	for key := range d.deleted {
		s, ok := spans[key]
		if !ok {
			return d.renderAll()
		}
		replace[s.start] = nil
		skip[s.start] = s.end
	}
	for key, value := range d.edits {
		s, ok := spans[key]
		if !ok {
			return d.renderAll()
		}
		text, err := d.renderPair(key, value)
		if err != nil {
			return nil, err
		}
		replace[s.start] = text
		skip[s.start] = s.end
	}
	// New keys go right after the span of the nearest original key before
	// them, or else right before the nearest original key after them.
	after := map[int][]string{}  // last line index of anchor -> lines
	before := map[int][]string{} // first line index of anchor -> lines
	keys := d.Keys()
	for at, key := range keys {
		if !d.isAdded(key) {
			continue
		}
		text, err := d.renderPair(key, d.Node(key))
		if err != nil {
			return nil, err
		}
		placed := false
		for j := at - 1; j >= 0 && !placed; j-- {
			if s, ok := spans[keys[j]]; ok && !d.isAdded(keys[j]) {
				after[s.end-1] = append(after[s.end-1], text...)
				placed = true
			}
		}
		for j := at + 1; j < len(keys) && !placed; j++ {
			if s, ok := spans[keys[j]]; ok && !d.isAdded(keys[j]) {
				before[s.start] = append(before[s.start], text...)
				placed = true
			}
		}
		if !placed {
			after[len(d.lines)-1] = append(after[len(d.lines)-1], text...)
		}
	}
	var out []string
	for i := 0; i < len(d.lines); {
		out = append(out, before[i]...)
		if end, ok := skip[i]; ok {
			out = append(out, replace[i]...)
			for j := i; j < end; j++ {
				out = append(out, after[j]...)
			}
			i = end
			continue
		}
		out = append(out, d.lines[i])
		out = append(out, after[i]...)
		i++
	}
	return []byte(strings.Join(out, "\n") + "\n"), nil
}

type keySpan struct {
	key        string
	start, end int
}

// originalSpans finds, for each top-level key in the source lines, the lines
// holding its key and value. Comment and blank lines after a value belong to
// whatever follows, so they are never rewritten.
func originalSpans(lines []string) ([]keySpan, error) {
	var file yaml.Node
	if err := yaml.Unmarshal([]byte(strings.Join(lines, "\n")+"\n"), &file); err != nil {
		return nil, err
	}
	if len(file.Content) != 1 {
		return nil, errors.New("record must be a YAML mapping")
	}
	root := file.Content[0]
	var spans []keySpan
	for i := 0; i+1 < len(root.Content); i += 2 {
		k := root.Content[i]
		start := k.Line - 1
		end := len(lines)
		if i+2 < len(root.Content) {
			end = root.Content[i+2].Line - 1
		}
		for end > start+1 {
			t := strings.TrimSpace(lines[end-1])
			if t == "" || (strings.HasPrefix(t, "#") && !strings.HasPrefix(lines[end-1], " ")) || t == "---" || t == "..." {
				end--
				continue
			}
			break
		}
		spans = append(spans, keySpan{key: k.Value, start: start, end: end})
	}
	return spans, nil
}

func (d *Doc) renderPair(key string, value *yaml.Node) ([]string, error) {
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value,
	}}
	text, err := encode(m, d.compact)
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n"), nil
}

func (d *Doc) renderAll() ([]byte, error) {
	text, err := encode(d.root, d.compact)
	if err != nil {
		return nil, err
	}
	return []byte(text), nil
}

// encode writes a mapping with two-space indents. In compact mode a block
// sequence sits at its key's indent, the style most hand-written YAML uses.
func encode(m *yaml.Node, compact bool) (string, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		return "", fmt.Errorf("encode yaml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	text := buf.String()
	if !compact {
		return text, nil
	}
	return compactSequences(text), nil
}

var blockScalarHeader = regexp.MustCompile(`(^|: |^- )[|>][0-9+-]*$`)

// compactSequences moves each block sequence under a mapping key two columns
// left: "key:\n  - a" becomes "key:\n- a". Everything below a moved dash
// moves with it, so the document means the same.
func compactSequences(text string) string {
	lines := strings.Split(text, "\n")
	type shift struct{ indent, by int }
	var stack []shift
	block, blockShift := -1, 0 // indent of an open block scalar's header line, and its shift
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " ")
		indent := len(line) - len(trimmed)
		if trimmed == "" {
			continue
		}
		if block >= 0 {
			if indent > block {
				// Text of a | or > scalar: move it with its key, never read it as YAML.
				if blockShift > 0 && blockShift <= indent {
					lines[i] = line[blockShift:]
				}
				continue
			}
			block = -1
		}
		for len(stack) > 0 && indent < stack[len(stack)-1].indent {
			stack = stack[:len(stack)-1]
		}
		total := 0
		for _, s := range stack {
			total += s.by
		}
		if blockScalarHeader.MatchString(trimmed) {
			block, blockShift = indent, total
		}
		if strings.HasPrefix(trimmed, "- ") || trimmed == "-" {
			if i > 0 {
				prev := strings.TrimRight(lines[i-1], " ")
				prevTrim := strings.TrimLeft(prev, " ")
				prevIndent := len(prev) - len(prevTrim)
				if strings.HasSuffix(prev, ":") && !strings.HasPrefix(prevTrim, "- ") && indent == prevIndent+2 && (len(stack) == 0 || stack[len(stack)-1].indent != indent) {
					stack = append(stack, shift{indent: indent, by: 2})
					total += 2
				}
			}
		}
		if total > 0 && total <= indent {
			lines[i] = line[total:]
		}
	}
	return strings.Join(lines, "\n")
}

// Value converts a node to plain Go values for JSON and filters. Scalars keep
// their source text, so timestamps print as written.
func Value(n *yaml.Node) any {
	if n == nil {
		return nil
	}
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 1 {
			return Value(n.Content[0])
		}
		return nil
	case yaml.AliasNode:
		return Value(n.Alias)
	case yaml.SequenceNode:
		out := make([]any, 0, len(n.Content))
		for _, c := range n.Content {
			out = append(out, Value(c))
		}
		return out
	case yaml.MappingNode:
		out := map[string]any{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			out[n.Content[i].Value] = Value(n.Content[i+1])
		}
		return out
	}
	switch n.ShortTag() {
	case "!!null":
		return nil
	case "!!bool":
		if b, err := strconv.ParseBool(n.Value); err == nil {
			return b
		}
	case "!!int":
		if v, err := strconv.ParseInt(n.Value, 0, 64); err == nil {
			return v
		}
	case "!!float":
		if v, err := strconv.ParseFloat(n.Value, 64); err == nil {
			return v
		}
	}
	return n.Value
}

// Map returns every top-level key with its plain value.
func (d *Doc) Map() map[string]any {
	return Value(d.root).(map[string]any)
}
