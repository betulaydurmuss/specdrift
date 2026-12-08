package yaml

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func mustParse(t *testing.T, src string) *Node {
	t.Helper()
	n, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("%v\n%s", err, src)
	}
	return n
}

func asJSON(t *testing.T, n *Node) string {
	t.Helper()
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestDocument(t *testing.T) {
	src := `---
# a comment
openapi: 3.0.3
info:
  title: "Pantry: API"   # trailing comment
  version: '1.0'
  description: |
    First line.
      Indented.

    Last.
  summary: >-
    folded
    text
paths:
  /items/{id}:
    get:
      tags: [items, "read only"]
      parameters:
        - name: id
          in: path
          required: true
          schema: {type: integer, minimum: 1}
        -
          name: q
          in: query
      responses:
        '200':
          description: ok
empty:
nothing: ~
list:
- 1
- 2.5
- true
- null
- "x # not a comment"
- 'it''s'
long: this plain
  scalar wraps
`
	n := mustParse(t, src)
	if got := n.Get("openapi").Str(); got != "3.0.3" || n.Get("openapi").Tag != Str {
		t.Fatalf("openapi %q %s", got, n.Get("openapi").Tag)
	}
	info := n.Get("info")
	if info.Get("title").Str() != "Pantry: API" || info.Get("version").Str() != "1.0" {
		t.Fatalf("info %+v", info)
	}
	if d := info.Get("description").Str(); d != "First line.\n  Indented.\n\nLast.\n" {
		t.Fatalf("literal %q", d)
	}
	if s := info.Get("summary").Str(); s != "folded text" {
		t.Fatalf("folded %q", s)
	}
	op := n.Get("paths").Get("/items/{id}").Get("get")
	if tags := op.Get("tags"); tags.Kind != List || len(tags.Items) != 2 || tags.Items[1].Str() != "read only" {
		t.Fatalf("tags %+v", tags)
	}
	params := op.Get("parameters")
	if len(params.Items) != 2 || params.Items[0].Get("name").Str() != "id" || !params.Items[0].Get("required").Bool() {
		t.Fatalf("params %s", asJSON(t, params))
	}
	if min, ok := params.Items[0].Get("schema").Get("minimum").Float(); !ok || min != 1 {
		t.Fatal("flow mapping")
	}
	if params.Items[1].Get("in").Str() != "query" {
		t.Fatal("item on the next line")
	}
	if op.Get("responses").Get("200").Get("description").Str() != "ok" {
		t.Fatal("quoted key")
	}
	if n.Get("empty").Tag != Null || n.Get("nothing").Tag != Null {
		t.Fatal("nulls")
	}
	if got := asJSON(t, n.Get("list")); got != `[1,2.5,true,null,"x # not a comment","it's"]` {
		t.Fatalf("list %s", got)
	}
	if n.Get("long").Str() != "this plain scalar wraps" {
		t.Fatalf("plain continuation %q", n.Get("long").Str())
	}
	if n.Keys[0] != "openapi" || n.Keys[2] != "paths" {
		t.Fatalf("order %v", n.Keys)
	}
}

func TestListOfMaps(t *testing.T) {
	n := mustParse(t, "servers:\n  - url: https://a.example\n    description: one\n  - url: https://b.example\n")
	s := n.Get("servers")
	if len(s.Items) != 2 || s.Items[0].Get("description").Str() != "one" || s.Items[1].Get("url").Str() != "https://b.example" {
		t.Fatalf("%s", asJSON(t, s))
	}
	n = mustParse(t, "a:\n- x\n- y\nb: 1\n")
	if len(n.Get("a").Items) != 2 || n.Get("b").Str() != "1" {
		t.Fatalf("%s", asJSON(t, n))
	}
	n = mustParse(t, "- - 1\n  - 2\n- [3]\n")
	if asJSON(t, n) != "[[1,2],[3]]" {
		t.Fatalf("%s", asJSON(t, n))
	}
}

func TestScalars(t *testing.T) {
	n := mustParse(t, `a: "tab\tquote\"\u00e9"
b: 0x1F
c: 1e3
d: -7
e: yes
f: "multi
  line"
g: |+
  keep

h: '2026-01-01'
`)
	cases := map[string][2]string{
		"a": {"tab\tquote\"\u00e9", Str},
		"b": {"0x1F", Str},
		"c": {"1e3", Float},
		"d": {"-7", Int},
		"e": {"yes", Str},
		"f": {"multi line", Str},
		"g": {"keep\n\n", Str},
		"h": {"2026-01-01", Str},
	}
	for k, want := range cases {
		v := n.Get(k)
		if v.Value != want[0] || v.Tag != want[1] {
			t.Errorf("%s: %q %s, want %q %s", k, v.Value, v.Tag, want[0], want[1])
		}
	}
}

func TestJSON(t *testing.T) {
	n := mustParse(t, ` {"b": 1, "a": [true, null, 2.5, "s"], "c": {"d": {}}}`)
	if n.Keys[0] != "b" || n.Get("a").Items[2].Tag != Float || n.Get("a").Items[1].Tag != Null {
		t.Fatalf("%+v", n)
	}
	if got := asJSON(t, n); got != `{"b":1,"a":[true,null,2.5,"s"],"c":{"d":{}}}` {
		t.Fatal(got)
	}
	m := n.Any().(map[string]any)
	if m["b"].(float64) != 1 || m["a"].([]any)[0] != true {
		t.Fatalf("%v", m)
	}
	if _, err := Parse([]byte(`{"a": 1} {`)); err == nil {
		t.Fatal("trailing data accepted")
	}
}

func TestErrors(t *testing.T) {
	bad := map[string]string{
		"a: 1\na: 2\n":            "duplicate key",
		"a: &x 1\n":               "anchors",
		"a: !!str 1\n":            "tags",
		"a:\n\tb: 1\n":            "tab",
		"a: 1\n  b: 2\n":          "indentation",
		"just text\n":             "expected",
		"a: [1, 2\n":              "flow",
		"a: \"open\n":             "unterminated",
		"a: 1\n---\nb: 2\n":       "one document",
		"<<: {a: 1}\n":            "merge keys",
		"a: \"bad \\q escape\"\n": "unknown escape",
	}
	for src, want := range bad {
		_, err := Parse([]byte(src))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", src, err, want)
		}
	}
	_, err := Parse([]byte("a: 1\nb:\n  - x\n   - y\n"))
	var e *Error
	if !errors.As(err, &e) || e.Line != 4 {
		t.Errorf("line number: %v", err)
	}
}

func TestEmpty(t *testing.T) {
	n := mustParse(t, "# only a comment\n")
	if n.Kind != Scalar || n.Tag != Null {
		t.Fatalf("%+v", n)
	}
}
