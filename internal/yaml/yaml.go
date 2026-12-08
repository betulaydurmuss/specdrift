// Package yaml reads the part of YAML that API descriptions use, and JSON,
// into an ordered tree.
//
// Supported: block mappings and sequences, plain, single- and double-quoted
// scalars, literal (|) and folded (>) block scalars, single-line flow
// collections, comments and a leading document marker. Anchors, aliases,
// tags and multiple documents are refused with an error rather than
// misread.
package yaml

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Kind is the shape of a node.
type Kind int

// Node kinds.
const (
	Scalar Kind = iota
	Map
	List
)

// Scalar tags.
const (
	Str   = "str"
	Int   = "int"
	Float = "float"
	Bool  = "bool"
	Null  = "null"
)

// Node is one value. Maps keep their keys in document order.
type Node struct {
	Kind  Kind
	Keys  []string
	Vals  []*Node
	Items []*Node
	Value string
	Tag   string
	Line  int
}

// Get returns a map entry, or nil.
func (n *Node) Get(key string) *Node {
	if n == nil || n.Kind != Map {
		return nil
	}
	for i, k := range n.Keys {
		if k == key {
			return n.Vals[i]
		}
	}
	return nil
}

// Str returns a scalar's text, or "" for anything else.
func (n *Node) Str() string {
	if n == nil || n.Kind != Scalar || n.Tag == Null {
		return ""
	}
	return n.Value
}

// Bool reports whether the node is the scalar true.
func (n *Node) Bool() bool { return n != nil && n.Kind == Scalar && n.Tag == Bool && n.Value == "true" }

// Float returns a numeric scalar's value.
func (n *Node) Float() (float64, bool) {
	if n == nil || n.Kind != Scalar || (n.Tag != Int && n.Tag != Float) {
		return 0, false
	}
	f, err := strconv.ParseFloat(n.Value, 64)
	return f, err == nil
}

// Any converts the node to plain Go values: map[string]any, []any,
// string, float64, bool and nil.
func (n *Node) Any() any {
	if n == nil {
		return nil
	}
	switch n.Kind {
	case Map:
		m := make(map[string]any, len(n.Keys))
		for i, k := range n.Keys {
			m[k] = n.Vals[i].Any()
		}
		return m
	case List:
		l := make([]any, len(n.Items))
		for i, it := range n.Items {
			l[i] = it.Any()
		}
		return l
	}
	switch n.Tag {
	case Null:
		return nil
	case Bool:
		return n.Value == "true"
	case Int, Float:
		f, _ := strconv.ParseFloat(n.Value, 64)
		return f
	}
	return n.Value
}

// MarshalJSON writes the node as JSON with map keys in document order.
func (n *Node) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	if err := n.writeJSON(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func (n *Node) writeJSON(b *bytes.Buffer) error {
	if n == nil {
		b.WriteString("null")
		return nil
	}
	switch n.Kind {
	case Map:
		b.WriteByte('{')
		for i, k := range n.Keys {
			if i > 0 {
				b.WriteByte(',')
			}
			kb, _ := json.Marshal(k)
			b.Write(kb)
			b.WriteByte(':')
			if err := n.Vals[i].writeJSON(b); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case List:
		b.WriteByte('[')
		for i, it := range n.Items {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := it.writeJSON(b); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	default:
		switch n.Tag {
		case Null:
			b.WriteString("null")
		case Bool, Int:
			b.WriteString(n.Value)
		case Float:
			f, err := strconv.ParseFloat(n.Value, 64)
			if err != nil {
				return err
			}
			fb, _ := json.Marshal(f)
			b.Write(fb)
		default:
			sb, _ := json.Marshal(n.Value)
			b.Write(sb)
		}
	}
	return nil
}

// Error is a parse error with its line.
type Error struct {
	Line int
	Msg  string
}

func (e *Error) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

// Parse reads YAML or JSON. A document whose first non-space character is
// { or [ is read as JSON.
func Parse(src []byte) (*Node, error) {
	src = bytes.TrimPrefix(src, []byte("\xef\xbb\xbf"))
	t := bytes.TrimLeft(src, " \t\r\n")
	if len(t) > 0 && (t[0] == '{' || t[0] == '[') {
		return parseJSON(src)
	}
	return parseYAML(string(src))
}

/* JSON */

func parseJSON(src []byte) (*Node, error) {
	dec := json.NewDecoder(bytes.NewReader(src))
	dec.UseNumber()
	n, err := jsonValue(dec)
	if err != nil {
		return nil, fmt.Errorf("json: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("json: data after the document")
	}
	return n, nil
}

func jsonValue(dec *json.Decoder) (*Node, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch v := tok.(type) {
	case json.Delim:
		switch v {
		case '{':
			n := &Node{Kind: Map}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, _ := kt.(string)
				val, err := jsonValue(dec)
				if err != nil {
					return nil, err
				}
				n.Keys = append(n.Keys, k)
				n.Vals = append(n.Vals, val)
			}
			_, err := dec.Token()
			return n, err
		case '[':
			n := &Node{Kind: List}
			for dec.More() {
				val, err := jsonValue(dec)
				if err != nil {
					return nil, err
				}
				n.Items = append(n.Items, val)
			}
			_, err := dec.Token()
			return n, err
		}
		return nil, fmt.Errorf("unexpected %v", v)
	case string:
		return &Node{Value: v, Tag: Str}, nil
	case json.Number:
		tag := Int
		if strings.ContainsAny(string(v), ".eE") {
			tag = Float
		}
		return &Node{Value: string(v), Tag: tag}, nil
	case bool:
		return &Node{Value: strconv.FormatBool(v), Tag: Bool}, nil
	default:
		return &Node{Tag: Null}, nil
	}
}

/* YAML */

type line struct {
	num    int
	indent int
	raw    string // without the indent
}

type parser struct {
	lines []line
	pos   int
}

func parseYAML(src string) (*Node, error) {
	p := &parser{}
	for i, l := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimLeft(l, " ")
		if strings.HasPrefix(trimmed, "\t") {
			return nil, &Error{i + 1, "tab used for indentation"}
		}
		p.lines = append(p.lines, line{num: i + 1, indent: len(l) - len(trimmed), raw: strings.TrimRight(trimmed, " \t")})
	}
	p.skip()
	if p.pos < len(p.lines) && strings.HasPrefix(p.lines[p.pos].raw, "%") {
		return nil, &Error{p.lines[p.pos].num, "directives are not supported"}
	}
	if p.pos < len(p.lines) && (p.lines[p.pos].raw == "---" || strings.HasPrefix(p.lines[p.pos].raw, "--- ")) {
		p.pos++
		p.skip()
	}
	if p.pos >= len(p.lines) {
		return &Node{Tag: Null}, nil
	}
	n, err := p.block(p.lines[p.pos].indent)
	if err != nil {
		return nil, err
	}
	p.skip()
	if p.pos < len(p.lines) {
		l := p.lines[p.pos]
		if l.raw == "---" || l.raw == "..." {
			return nil, &Error{l.num, "only one document is supported"}
		}
		return nil, &Error{l.num, "unexpected indentation"}
	}
	return n, nil
}

// skip moves past blank and comment-only lines.
func (p *parser) skip() {
	for p.pos < len(p.lines) {
		r := p.lines[p.pos].raw
		if r != "" && !strings.HasPrefix(r, "#") {
			return
		}
		p.pos++
	}
}

func (p *parser) block(indent int) (*Node, error) {
	p.skip()
	l := p.lines[p.pos]
	if isItem(l.raw) {
		return p.list(indent)
	}
	return p.mapping(indent)
}

func isItem(raw string) bool { return raw == "-" || strings.HasPrefix(raw, "- ") }

func (p *parser) list(indent int) (*Node, error) {
	n := &Node{Kind: List, Line: p.lines[p.pos].num}
	for {
		p.skip()
		if p.pos >= len(p.lines) {
			return n, nil
		}
		l := p.lines[p.pos]
		if l.indent < indent || !isItem(l.raw) {
			return n, nil
		}
		if docMarker(l) {
			return n, nil
		}
		if l.indent > indent {
			return nil, &Error{l.num, "unexpected indentation in a list"}
		}
		rest := strings.TrimLeft(strings.TrimPrefix(l.raw, "-"), " ")
		var item *Node
		var err error
		switch {
		case rest == "" || strings.HasPrefix(rest, "#"):
			p.pos++
			p.skip()
			if p.pos >= len(p.lines) || p.lines[p.pos].indent <= indent {
				item = &Node{Tag: Null, Line: l.num}
			} else {
				item, err = p.block(p.lines[p.pos].indent)
			}
		case isItem(rest):
			// "- - x" opens a nested list indented to the inner dash.
			col := l.indent + (len(l.raw) - len(rest))
			p.lines[p.pos] = line{num: l.num, indent: col, raw: rest}
			item, err = p.list(col)
		case keyAt(rest) >= 0 && rest[0] != '[' && rest[0] != '{':
			// "- key: value" opens a mapping indented to the key.
			col := l.indent + (len(l.raw) - len(rest))
			p.lines[p.pos] = line{num: l.num, indent: col, raw: rest}
			item, err = p.mapping(col)
		default:
			p.pos++
			item, err = p.inline(rest, l, indent)
		}
		if err != nil {
			return nil, err
		}
		n.Items = append(n.Items, item)
	}
}

func (p *parser) mapping(indent int) (*Node, error) {
	n := &Node{Kind: Map, Line: p.lines[p.pos].num}
	for {
		p.skip()
		if p.pos >= len(p.lines) {
			return n, nil
		}
		l := p.lines[p.pos]
		if l.indent < indent {
			return n, nil
		}
		if docMarker(l) {
			return n, nil
		}
		if l.indent > indent {
			return nil, &Error{l.num, "unexpected indentation"}
		}
		if isItem(l.raw) {
			return n, nil
		}
		at := keyAt(l.raw)
		if at < 0 {
			return nil, &Error{l.num, fmt.Sprintf("expected \"key: value\", found %q", clip(l.raw))}
		}
		key, err := unquoteKey(l.raw[:at], l.num)
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(key, "<<") {
			return nil, &Error{l.num, "merge keys are not supported"}
		}
		for _, k := range n.Keys {
			if k == key {
				return nil, &Error{l.num, fmt.Sprintf("duplicate key %q", key)}
			}
		}
		rest := strings.TrimLeft(l.raw[at+1:], " ")
		p.pos++
		var val *Node
		if rest == "" || strings.HasPrefix(rest, "#") {
			p.skip()
			switch {
			case p.pos < len(p.lines) && p.lines[p.pos].indent > indent:
				val, err = p.block(p.lines[p.pos].indent)
			case p.pos < len(p.lines) && p.lines[p.pos].indent == indent && isItem(p.lines[p.pos].raw):
				val, err = p.list(indent)
			default:
				val = &Node{Tag: Null, Line: l.num}
			}
		} else {
			val, err = p.inline(rest, l, indent)
		}
		if err != nil {
			return nil, err
		}
		n.Keys = append(n.Keys, key)
		n.Vals = append(n.Vals, val)
	}
}

// inline reads the value written after "key:" or "- ".
func (p *parser) inline(rest string, l line, indent int) (*Node, error) {
	switch rest[0] {
	case '&', '*':
		return nil, &Error{l.num, "anchors and aliases are not supported"}
	case '!':
		return nil, &Error{l.num, "tags are not supported"}
	case '|', '>':
		return p.blockScalar(rest, l, indent)
	case '[', '{':
		src := stripComment(rest)
		for depth(src) > 0 && p.pos < len(p.lines) {
			src += " " + stripComment(p.lines[p.pos].raw)
			p.pos++
		}
		f := &flow{s: src, line: l.num}
		n, err := f.value()
		if err != nil {
			return nil, err
		}
		f.space()
		if f.i < len(f.s) {
			return nil, &Error{l.num, "text after a flow collection"}
		}
		return n, nil
	case '"', '\'':
		src := rest
		// A quoted scalar may continue on following lines.
		for !closed(src) && p.pos < len(p.lines) {
			next := p.lines[p.pos].raw
			switch {
			case next == "":
				src += "\n"
			case strings.HasSuffix(src, "\n"):
				src += next
			default:
				src += " " + next
			}
			p.pos++
		}
		v, end, err := quoted(src, l.num)
		if err != nil {
			return nil, err
		}
		if tail := strings.TrimSpace(src[end:]); tail != "" && !strings.HasPrefix(tail, "#") {
			return nil, &Error{l.num, "text after a quoted scalar"}
		}
		return &Node{Value: v, Tag: Str, Line: l.num}, nil
	}
	v := stripComment(rest)
	// Plain scalars may continue on more indented lines.
	for p.pos < len(p.lines) {
		next := p.lines[p.pos]
		if next.raw == "" || strings.HasPrefix(next.raw, "#") || next.indent <= indent || keyAt(next.raw) >= 0 || isItem(next.raw) {
			break
		}
		v += " " + stripComment(next.raw)
		p.pos++
	}
	return plain(v, l.num), nil
}

func (p *parser) blockScalar(head string, l line, indent int) (*Node, error) {
	style := head[0]
	chomp := byte(0)
	explicit := 0
	for _, c := range stripComment(head[1:]) {
		switch {
		case c == '-' || c == '+':
			chomp = byte(c)
		case c >= '1' && c <= '9':
			explicit = int(c - '0')
		default:
			return nil, &Error{l.num, fmt.Sprintf("bad block scalar header %q", head)}
		}
	}
	var body []line
	for p.pos < len(p.lines) {
		next := p.lines[p.pos]
		if next.raw != "" && next.indent <= indent {
			break
		}
		body = append(body, next)
		p.pos++
	}
	trailing := 0
	for len(body) > 0 && body[len(body)-1].raw == "" {
		body = body[:len(body)-1]
		trailing++
	}
	at := indent + explicit
	if explicit == 0 {
		at = -1
		for _, b := range body {
			if b.raw != "" {
				at = b.indent
				break
			}
		}
	}
	var out strings.Builder
	prevMore := false
	for i, b := range body {
		text := ""
		if b.raw != "" {
			text = strings.Repeat(" ", max(0, b.indent-at)) + b.raw
		}
		if style == '|' {
			out.WriteString(text)
			out.WriteByte('\n')
			continue
		}
		more := strings.HasPrefix(text, " ")
		switch {
		case i == 0:
		case text == "" || prevMore || more:
			out.WriteByte('\n')
		case body[i-1].raw == "":
		default:
			out.WriteByte(' ')
		}
		out.WriteString(text)
		prevMore = more
		if i == len(body)-1 {
			out.WriteByte('\n')
		}
	}
	s := out.String()
	switch chomp {
	case '-':
		s = strings.TrimRight(s, "\n")
	case '+':
		s += strings.Repeat("\n", trailing)
	}
	return &Node{Value: s, Tag: Str, Line: l.num}, nil
}

// keyAt finds the colon that ends a mapping key, or -1.
func keyAt(s string) int {
	inQ := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inQ != 0:
			if c == inQ {
				if inQ == '\'' && i+1 < len(s) && s[i+1] == '\'' {
					i++
					continue
				}
				inQ = 0
			} else if c == '\\' && inQ == '"' {
				i++
			}
		case (c == '"' || c == '\'') && i == 0:
			inQ = c
		case c == '#' && i > 0 && s[i-1] == ' ':
			return -1
		case c == ':' && (i+1 == len(s) || s[i+1] == ' '):
			return i
		case (c == '[' || c == '{') && i == 0:
			return -1
		}
	}
	return -1
}

func unquoteKey(k string, num int) (string, error) {
	k = strings.TrimSpace(k)
	if k != "" && (k[0] == '"' || k[0] == '\'') {
		v, end, err := quoted(k, num)
		if err != nil {
			return "", err
		}
		if end != len(k) {
			return "", &Error{num, "text after a quoted key"}
		}
		return v, nil
	}
	return k, nil
}

func stripComment(s string) string {
	inQ := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQ != 0 {
			if c == '\\' && inQ == '"' {
				i++
			} else if c == inQ {
				inQ = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			if i == 0 || strings.ContainsRune(" [{,:", rune(s[i-1])) {
				inQ = c
			}
			continue
		}
		if c == '#' && (i == 0 || s[i-1] == ' ') {
			return strings.TrimRight(s[:i], " ")
		}
	}
	return s
}

func closed(s string) bool {
	q := s[0]
	for i := 1; i < len(s); i++ {
		if q == '"' && s[i] == '\\' {
			i++
			continue
		}
		if s[i] == q {
			if q == '\'' && i+1 < len(s) && s[i+1] == '\'' {
				i++
				continue
			}
			return true
		}
	}
	return false
}

func depth(s string) int {
	d := 0
	inQ := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQ != 0 {
			if c == '\\' && inQ == '"' {
				i++
			} else if c == inQ {
				inQ = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			inQ = c
		case '[', '{':
			d++
		case ']', '}':
			d--
		}
	}
	return d
}

// quoted reads a quoted scalar at the start of s and returns its value and
// the index just after the closing quote.
func quoted(s string, num int) (string, int, error) {
	q := s[0]
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		if q == '\'' {
			if c == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					b.WriteByte('\'')
					i++
					continue
				}
				return b.String(), i + 1, nil
			}
			b.WriteByte(c)
			continue
		}
		switch c {
		case '"':
			return b.String(), i + 1, nil
		case '\\':
			if i+1 >= len(s) {
				return "", 0, &Error{num, "unfinished escape"}
			}
			i++
			switch e := s[i]; e {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case '0':
				b.WriteByte(0)
			case '"', '\\', '/', ' ':
				b.WriteByte(e)
			case 'u', 'U', 'x':
				n := map[byte]int{'x': 2, 'u': 4, 'U': 8}[e]
				if i+n >= len(s) {
					return "", 0, &Error{num, "short unicode escape"}
				}
				r, err := strconv.ParseUint(s[i+1:i+1+n], 16, 32)
				if err != nil {
					return "", 0, &Error{num, "bad unicode escape"}
				}
				b.WriteRune(rune(r))
				i += n
			default:
				return "", 0, &Error{num, fmt.Sprintf("unknown escape \\%c", e)}
			}
		default:
			b.WriteByte(c)
		}
	}
	return "", 0, &Error{num, "unterminated quoted scalar"}
}

// plain types an unquoted scalar the way YAML 1.2's core schema does.
func plain(s string, num int) *Node {
	n := &Node{Value: s, Tag: Str, Line: num}
	switch s {
	case "", "~", "null", "Null", "NULL":
		n.Tag, n.Value = Null, ""
		return n
	case "true", "True", "TRUE":
		n.Tag, n.Value = Bool, "true"
		return n
	case "false", "False", "FALSE":
		n.Tag, n.Value = Bool, "false"
		return n
	case ".inf", ".Inf", "-.inf", ".nan", ".NaN":
		return n
	}
	if _, err := strconv.ParseInt(s, 10, 64); err == nil {
		n.Tag = Int
		return n
	}
	if strings.ContainsAny(s, "0123456789") && !strings.HasPrefix(s, "0x") {
		if _, err := strconv.ParseFloat(s, 64); err == nil && !strings.ContainsAny(s, "_") {
			n.Tag = Float
		}
	}
	return n
}

/* flow collections */

type flow struct {
	s    string
	i    int
	line int
}

func (f *flow) space() {
	for f.i < len(f.s) && f.s[f.i] == ' ' {
		f.i++
	}
}

func (f *flow) err(msg string) error { return &Error{f.line, "flow collection: " + msg} }

func (f *flow) value() (*Node, error) {
	f.space()
	if f.i >= len(f.s) {
		return nil, f.err("unexpected end of flow collection")
	}
	switch f.s[f.i] {
	case '[':
		f.i++
		n := &Node{Kind: List, Line: f.line}
		for {
			f.space()
			if f.i < len(f.s) && f.s[f.i] == ']' {
				f.i++
				return n, nil
			}
			v, err := f.value()
			if err != nil {
				return nil, err
			}
			n.Items = append(n.Items, v)
			if err := f.sep(']'); err != nil {
				return nil, err
			}
		}
	case '{':
		f.i++
		n := &Node{Kind: Map, Line: f.line}
		for {
			f.space()
			if f.i < len(f.s) && f.s[f.i] == '}' {
				f.i++
				return n, nil
			}
			k, err := f.scalar(true)
			if err != nil {
				return nil, err
			}
			f.space()
			if f.i >= len(f.s) || f.s[f.i] != ':' {
				return nil, f.err("expected : in flow mapping")
			}
			f.i++
			v, err := f.value()
			if err != nil {
				return nil, err
			}
			n.Keys = append(n.Keys, k.Value)
			n.Vals = append(n.Vals, v)
			if err := f.sep('}'); err != nil {
				return nil, err
			}
		}
	}
	return f.scalar(false)
}

func (f *flow) sep(end byte) error {
	f.space()
	if f.i < len(f.s) && f.s[f.i] == ',' {
		f.i++
		return nil
	}
	if f.i < len(f.s) && f.s[f.i] == end {
		return nil
	}
	return f.err(fmt.Sprintf("expected , or %c", end))
}

func (f *flow) scalar(key bool) (*Node, error) {
	f.space()
	if f.i < len(f.s) && (f.s[f.i] == '"' || f.s[f.i] == '\'') {
		v, end, err := quoted(f.s[f.i:], f.line)
		if err != nil {
			return nil, err
		}
		f.i += end
		return &Node{Value: v, Tag: Str, Line: f.line}, nil
	}
	start := f.i
	for f.i < len(f.s) {
		c := f.s[f.i]
		if c == ',' || c == ']' || c == '}' || (c == ':' && (key || f.i+1 == len(f.s) || f.s[f.i+1] == ' ')) {
			break
		}
		f.i++
	}
	return plain(strings.TrimSpace(f.s[start:f.i]), f.line), nil
}

func clip(s string) string {
	if len(s) > 40 {
		return s[:40] + "..."
	}
	return s
}

func docMarker(l line) bool { return l.indent == 0 && (l.raw == "---" || l.raw == "...") }
