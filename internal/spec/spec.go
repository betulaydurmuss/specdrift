// Package spec loads an OpenAPI 3 description into a model that is easy to
// compare and to serve: operations with their parameters, bodies and
// responses, and schemas with local references resolved.
package spec

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/betulaydurmuss/specdrift/internal/yaml"
)

// Spec is one API description.
type Spec struct {
	Source      string     `json:"source"`
	OpenAPI     string     `json:"openapi"`
	Title       string     `json:"title"`
	Version     string     `json:"version"`
	Description string     `json:"description,omitempty"`
	Servers     []string   `json:"servers,omitempty"`
	Ops         []*Op      `json:"operations"`
	Schemas     []*Schema  `json:"schemas"`
	Problems    []*Problem `json:"problems,omitempty"`

	byKey map[string]*Op
}

// Op is one operation: a method on a path.
type Op struct {
	Method      string      `json:"method"`
	Path        string      `json:"path"`
	ID          string      `json:"operation_id,omitempty"`
	Summary     string      `json:"summary,omitempty"`
	Description string      `json:"description,omitempty"`
	Tags        []string    `json:"tags,omitempty"`
	Deprecated  bool        `json:"deprecated,omitempty"`
	Params      []*Param    `json:"parameters,omitempty"`
	Body        *Body       `json:"body,omitempty"`
	Responses   []*Response `json:"responses"`
	Line        int         `json:"line"`
}

// Key identifies an operation across versions: "GET /items/{}". Path
// parameter names are left out so that renaming one is not a new endpoint.
func (o *Op) Key() string { return o.Method + " " + Template(o.Path) }

// Title is "GET /items/{id}".
func (o *Op) Title() string { return o.Method + " " + o.Path }

// Param is a parameter or a response header.
type Param struct {
	Name        string  `json:"name"`
	In          string  `json:"in"`
	Required    bool    `json:"required,omitempty"`
	Deprecated  bool    `json:"deprecated,omitempty"`
	Description string  `json:"description,omitempty"`
	Schema      *Schema `json:"schema,omitempty"`
	Example     any     `json:"example,omitempty"`
}

// Body is a request body.
type Body struct {
	Required    bool     `json:"required,omitempty"`
	Description string   `json:"description,omitempty"`
	Content     []*Media `json:"content"`
}

// Media is a schema and examples for one content type.
type Media struct {
	Type     string         `json:"type"`
	Schema   *Schema        `json:"schema,omitempty"`
	Example  any            `json:"example,omitempty"`
	Examples map[string]any `json:"examples,omitempty"`
}

// Response is one status code's response.
type Response struct {
	Code        string   `json:"code"`
	Description string   `json:"description,omitempty"`
	Content     []*Media `json:"content,omitempty"`
	Headers     []*Param `json:"headers,omitempty"`
}

// Schema is a JSON schema as OpenAPI uses it. Schemas reached through a
// $ref are the same pointer as the component, so recursive types are
// cycles; walk them with a visited set.
type Schema struct {
	Name        string    `json:"name,omitempty"` // component name
	Type        string    `json:"type,omitempty"`
	Format      string    `json:"format,omitempty"`
	Description string    `json:"description,omitempty"`
	Nullable    bool      `json:"nullable,omitempty"`
	ReadOnly    bool      `json:"read_only,omitempty"`
	WriteOnly   bool      `json:"write_only,omitempty"`
	Deprecated  bool      `json:"deprecated,omitempty"`
	Enum        []any     `json:"enum,omitempty"`
	Props       []*Prop   `json:"properties,omitempty"`
	Required    []string  `json:"required,omitempty"`
	Items       *Schema   `json:"items,omitempty"`
	Extra       *Schema   `json:"additional_properties,omitempty"`
	NoExtra     bool      `json:"no_additional_properties,omitempty"`
	OneOf       []*Schema `json:"one_of,omitempty"`
	AnyOf       []*Schema `json:"any_of,omitempty"`
	AllOf       []*Schema `json:"all_of,omitempty"`
	Pattern     string    `json:"pattern,omitempty"`
	Min         *float64  `json:"minimum,omitempty"`
	Max         *float64  `json:"maximum,omitempty"`
	ExclMin     bool      `json:"exclusive_minimum,omitempty"`
	ExclMax     bool      `json:"exclusive_maximum,omitempty"`
	MinLen      *int      `json:"min_length,omitempty"`
	MaxLen      *int      `json:"max_length,omitempty"`
	MinItems    *int      `json:"min_items,omitempty"`
	MaxItems    *int      `json:"max_items,omitempty"`
	Default     any       `json:"default,omitempty"`
	Example     any       `json:"example,omitempty"`
	Line        int       `json:"line,omitempty"`
}

// Prop is a named property.
type Prop struct {
	Name   string  `json:"name"`
	Schema *Schema `json:"schema"`
}

// Prop finds a property.
func (s *Schema) Prop(name string) *Schema {
	for _, p := range s.Props {
		if p.Name == name {
			return p.Schema
		}
	}
	return nil
}

// IsRequired reports whether a property is required.
func (s *Schema) IsRequired(name string) bool {
	for _, r := range s.Required {
		if r == name {
			return true
		}
	}
	return false
}

// Severity of a problem found while loading.
const (
	Error   = "error"
	Warning = "warning"
	Info    = "info"
)

// Problem is something wrong or doubtful in the description.
type Problem struct {
	Severity string `json:"severity"`
	Where    string `json:"where"`
	Message  string `json:"message"`
	Line     int    `json:"line,omitempty"`
}

// Methods in the order they are listed.
var Methods = []string{"GET", "PUT", "POST", "DELETE", "OPTIONS", "HEAD", "PATCH", "TRACE"}

// MaxSize is the largest file Load reads.
const MaxSize = 32 << 20

// Load reads a description from a file.
func Load(path string) (*Spec, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Size() > MaxSize {
		return nil, fmt.Errorf("%s: larger than %d MB", path, MaxSize>>20)
	}
	b, err := os.ReadFile(path) //nolint:gosec // the operator names the file
	if err != nil {
		return nil, err
	}
	s, err := Parse(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	s.Source = filepath.Base(path)
	return s, nil
}

// Parse reads a description from YAML or JSON. Structural problems that
// stop the model being built are errors; everything else is recorded in
// Problems.
func Parse(src []byte) (*Spec, error) {
	root, err := yaml.Parse(src)
	if err != nil {
		return nil, err
	}
	if root.Kind != yaml.Map {
		return nil, errors.New("not an OpenAPI document: the top level is not a mapping")
	}
	if root.Get("swagger") != nil {
		return nil, errors.New("swagger 2.0 is not supported; convert it to OpenAPI 3 first")
	}
	ver := root.Get("openapi").Str()
	if !strings.HasPrefix(ver, "3.") {
		return nil, fmt.Errorf("openapi version %q: want 3.x", ver)
	}
	b := &builder{root: root, schemas: map[string]*Schema{}, used: map[string]bool{}}
	s := &Spec{OpenAPI: ver, byKey: map[string]*Op{}}
	info := root.Get("info")
	s.Title, s.Version, s.Description = info.Get("title").Str(), info.Get("version").Str(), info.Get("description").Str()
	if s.Title == "" {
		b.problem(Warning, "info", "no title", info)
	}
	for _, sv := range items(root.Get("servers")) {
		if u := sv.Get("url").Str(); u != "" {
			s.Servers = append(s.Servers, u)
		}
	}
	comps := root.Get("components").Get("schemas")
	if comps != nil {
		for _, name := range comps.Keys {
			b.schemas[name] = &Schema{Name: name}
		}
		for i, name := range comps.Keys {
			b.fill(b.schemas[name], comps.Vals[i], "components.schemas."+name, 0)
			s.Schemas = append(s.Schemas, b.schemas[name])
		}
	}
	paths := root.Get("paths")
	if paths == nil || len(paths.Keys) == 0 {
		b.problem(Warning, "paths", "no paths", root)
	}
	if paths != nil {
		for i, p := range paths.Keys {
			b.path(s, p, paths.Vals[i])
		}
	}
	sort.SliceStable(s.Ops, func(i, j int) bool {
		if s.Ops[i].Path != s.Ops[j].Path {
			return s.Ops[i].Path < s.Ops[j].Path
		}
		return methodRank(s.Ops[i].Method) < methodRank(s.Ops[j].Method)
	})
	ids := map[string]*Op{}
	for _, op := range s.Ops {
		s.byKey[op.Key()] = op
		if op.ID == "" {
			continue
		}
		if prev := ids[op.ID]; prev != nil {
			b.problemAt(Error, op.Title(), fmt.Sprintf("operationId %q is also used by %s", op.ID, prev.Title()), op.Line)
		}
		ids[op.ID] = op
	}
	for _, sc := range s.Schemas {
		if !b.used[sc.Name] {
			b.problemAt(Info, "components.schemas."+sc.Name, "schema is never used", sc.Line)
		}
	}
	s.Problems = b.problems
	sort.SliceStable(s.Problems, func(i, j int) bool { return rank(s.Problems[i].Severity) < rank(s.Problems[j].Severity) })
	return s, nil
}

func methodRank(m string) int {
	for i, x := range Methods {
		if x == m {
			return i
		}
	}
	return len(Methods)
}

func rank(sev string) int {
	switch sev {
	case Error:
		return 0
	case Warning:
		return 1
	}
	return 2
}

// Op finds an operation by method and path; parameter names in the path
// do not have to match.
func (s *Spec) Op(method, path string) *Op {
	return s.byKey[strings.ToUpper(method)+" "+Template(path)]
}

// Schema finds a component schema by name.
func (s *Spec) Schema(name string) *Schema {
	for _, sc := range s.Schemas {
		if sc.Name == name {
			return sc
		}
	}
	return nil
}

// Count returns how many problems have a severity.
func (s *Spec) Count(sev string) int {
	n := 0
	for _, p := range s.Problems {
		if p.Severity == sev {
			n++
		}
	}
	return n
}

var pathParam = regexp.MustCompile(`\{([^{}/]+)\}`)

// Template replaces path parameter names with {}, so /items/{id} and
// /items/{itemId} compare equal.
func Template(p string) string { return pathParam.ReplaceAllString(p, "{}") }

// PathParams lists the parameter names in a path template.
func PathParams(p string) []string {
	var out []string
	for _, m := range pathParam.FindAllStringSubmatch(p, -1) {
		out = append(out, m[1])
	}
	return out
}

/* building */

type builder struct {
	root     *yaml.Node
	schemas  map[string]*Schema
	used     map[string]bool
	problems []*Problem
}

func (b *builder) problem(sev, where, msg string, n *yaml.Node) {
	line := 0
	if n != nil {
		line = n.Line
	}
	b.problemAt(sev, where, msg, line)
}

func (b *builder) problemAt(sev, where, msg string, line int) {
	b.problems = append(b.problems, &Problem{Severity: sev, Where: where, Message: msg, Line: line})
}

func items(n *yaml.Node) []*yaml.Node {
	if n == nil || n.Kind != yaml.List {
		return nil
	}
	return n.Items
}

// deref follows a $ref to a component other than a schema, up to a few
// hops. It returns nil and records a problem when the target is missing.
func (b *builder) deref(n *yaml.Node, where string) *yaml.Node {
	for hops := 0; n != nil && n.Get("$ref") != nil; hops++ {
		ref := n.Get("$ref").Str()
		if hops > 8 {
			b.problem(Error, where, "reference loop at "+ref, n)
			return nil
		}
		target := b.pointer(ref)
		if target == nil {
			b.problem(Error, where, "unresolved reference "+ref, n)
			return nil
		}
		n = target
	}
	return n
}

// pointer resolves a local JSON pointer such as #/components/parameters/Id.
func (b *builder) pointer(ref string) *yaml.Node {
	rest, ok := strings.CutPrefix(ref, "#/")
	if !ok {
		return nil
	}
	n := b.root
	for _, part := range strings.Split(rest, "/") {
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		switch n.Kind {
		case yaml.Map:
			n = n.Get(part)
		case yaml.List:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(n.Items) {
				return nil
			}
			n = n.Items[i]
		default:
			return nil
		}
		if n == nil {
			return nil
		}
	}
	return n
}

func (b *builder) path(s *Spec, p string, item *yaml.Node) {
	item = b.deref(item, p)
	if item == nil || item.Kind != yaml.Map {
		return
	}
	if !strings.HasPrefix(p, "/") {
		b.problem(Error, p, "path does not start with /", item)
	}
	shared := b.params(item.Get("parameters"), p)
	for i, k := range item.Keys {
		m := strings.ToUpper(k)
		if methodRank(m) == len(Methods) {
			continue
		}
		on := item.Vals[i]
		op := &Op{Method: m, Path: p, Line: on.Line,
			ID: on.Get("operationId").Str(), Summary: on.Get("summary").Str(), Description: on.Get("description").Str(),
			Deprecated: on.Get("deprecated").Bool()}
		for _, t := range items(on.Get("tags")) {
			op.Tags = append(op.Tags, t.Str())
		}
		where := op.Title()
		if op.ID == "" {
			b.problem(Warning, where, "no operationId", on)
		}
		// Operation parameters override path-level ones with the same name and location.
		own := b.params(on.Get("parameters"), where)
		op.Params = append(op.Params, own...)
		for _, sp := range shared {
			dup := false
			for _, o := range own {
				if o.Name == sp.Name && o.In == sp.In {
					dup = true
				}
			}
			if !dup {
				op.Params = append(op.Params, sp)
			}
		}
		b.checkPathParams(op, on)
		if rb := b.deref(on.Get("requestBody"), where); rb != nil {
			op.Body = &Body{Required: rb.Get("required").Bool(), Description: rb.Get("description").Str(), Content: b.content(rb.Get("content"), where+" request")}
		}
		resp := on.Get("responses")
		if resp == nil || len(resp.Keys) == 0 {
			b.problem(Warning, where, "no responses", on)
		}
		ok := false
		if resp != nil {
			for j, code := range resp.Keys {
				rn := b.deref(resp.Vals[j], where+" "+code)
				if rn == nil {
					continue
				}
				r := &Response{Code: code, Description: rn.Get("description").Str(), Content: b.content(rn.Get("content"), where+" "+code)}
				if rn.Get("description") == nil {
					b.problem(Warning, where+" "+code, "response has no description", rn)
				}
				if h := rn.Get("headers"); h != nil {
					for hi, name := range h.Keys {
						hn := b.deref(h.Vals[hi], where+" header "+name)
						if hn == nil {
							continue
						}
						r.Headers = append(r.Headers, &Param{Name: name, In: "header", Required: hn.Get("required").Bool(),
							Description: hn.Get("description").Str(), Schema: b.schema(hn.Get("schema"), where+" header "+name)})
					}
				}
				if strings.HasPrefix(code, "2") || strings.EqualFold(code, "2XX") || code == "default" {
					ok = true
				}
				op.Responses = append(op.Responses, r)
			}
		}
		if resp != nil && len(resp.Keys) > 0 && !ok {
			b.problem(Warning, where, "no success response", resp)
		}
		s.Ops = append(s.Ops, op)
	}
}

func (b *builder) checkPathParams(op *Op, n *yaml.Node) {
	where := op.Title()
	inPath := PathParams(op.Path)
	for _, name := range inPath {
		found := false
		for _, p := range op.Params {
			if p.In == "path" && p.Name == name {
				found = true
			}
		}
		if !found {
			b.problem(Error, where, fmt.Sprintf("path parameter {%s} is not described", name), n)
		}
	}
	for _, p := range op.Params {
		if p.In != "path" {
			continue
		}
		listed := false
		for _, name := range inPath {
			if name == p.Name {
				listed = true
			}
		}
		if !listed {
			b.problem(Error, where, fmt.Sprintf("path parameter %q is not in the path", p.Name), n)
		}
		if !p.Required {
			b.problem(Error, where, fmt.Sprintf("path parameter %q must be required", p.Name), n)
		}
	}
}

func (b *builder) params(n *yaml.Node, where string) []*Param {
	var out []*Param
	for _, pn := range items(n) {
		pn = b.deref(pn, where)
		if pn == nil {
			continue
		}
		p := &Param{Name: pn.Get("name").Str(), In: pn.Get("in").Str(), Required: pn.Get("required").Bool(),
			Deprecated: pn.Get("deprecated").Bool(), Description: pn.Get("description").Str(), Example: pn.Get("example").Any()}
		switch p.In {
		case "path", "query", "header", "cookie":
		default:
			b.problem(Error, where, fmt.Sprintf("parameter %q: location %q is not path, query, header or cookie", p.Name, p.In), pn)
		}
		if p.Name == "" {
			b.problem(Error, where, "parameter without a name", pn)
		}
		if sn := pn.Get("schema"); sn != nil {
			p.Schema = b.schema(sn, where+" parameter "+p.Name)
		} else if c := pn.Get("content"); c != nil && len(c.Vals) > 0 {
			p.Schema = b.schema(c.Vals[0].Get("schema"), where+" parameter "+p.Name)
		}
		out = append(out, p)
	}
	return out
}

func (b *builder) content(n *yaml.Node, where string) []*Media {
	if n == nil || n.Kind != yaml.Map {
		return nil
	}
	var out []*Media
	for i, ct := range n.Keys {
		mn := n.Vals[i]
		m := &Media{Type: ct, Schema: b.schema(mn.Get("schema"), where+" "+ct), Example: mn.Get("example").Any()}
		if ex := mn.Get("examples"); ex != nil && ex.Kind == yaml.Map {
			m.Examples = map[string]any{}
			for j, name := range ex.Keys {
				en := b.deref(ex.Vals[j], where+" example "+name)
				if en != nil {
					m.Examples[name] = en.Get("value").Any()
				}
			}
		}
		out = append(out, m)
	}
	return out
}

// MaxDepth bounds how deeply inline schemas may nest.
const MaxDepth = 64

func (b *builder) schema(n *yaml.Node, where string) *Schema {
	if n == nil {
		return nil
	}
	if ref := n.Get("$ref"); ref != nil {
		name, ok := strings.CutPrefix(ref.Str(), "#/components/schemas/")
		if !ok || b.schemas[name] == nil {
			b.problem(Error, where, "unresolved reference "+ref.Str(), n)
			return &Schema{Line: n.Line}
		}
		b.used[name] = true
		return b.schemas[name]
	}
	s := &Schema{}
	b.fill(s, n, where, 0)
	return s
}

func (b *builder) fill(s *Schema, n *yaml.Node, where string, depth int) {
	s.Line = n.Line
	if depth > MaxDepth {
		b.problem(Error, where, "schema nests too deeply", n)
		return
	}
	if n.Kind != yaml.Map {
		if n.Kind == yaml.Scalar && n.Tag == yaml.Bool {
			return // "true" accepts anything
		}
		b.problem(Error, where, "schema is not an object", n)
		return
	}
	if ref := n.Get("$ref"); ref != nil {
		// A component that is only a reference to another one.
		name, ok := strings.CutPrefix(ref.Str(), "#/components/schemas/")
		target := b.schemas[name]
		if !ok || target == nil {
			b.problem(Error, where, "unresolved reference "+ref.Str(), n)
			return
		}
		b.used[name] = true
		s.AllOf = []*Schema{target}
		return
	}
	sub := func(k string, x *yaml.Node) *Schema {
		if x == nil {
			return nil
		}
		if r := x.Get("$ref"); r != nil {
			return b.schema(x, where+"."+k)
		}
		c := &Schema{}
		b.fill(c, x, where+"."+k, depth+1)
		return c
	}
	t := n.Get("type")
	switch {
	case t == nil:
	case t.Kind == yaml.List: // OpenAPI 3.1: ["string", "null"]
		for _, it := range t.Items {
			if it.Str() == "null" {
				s.Nullable = true
			} else if s.Type == "" {
				s.Type = it.Str()
			}
		}
	default:
		s.Type = t.Str()
	}
	switch s.Type {
	case "", "object", "array", "string", "integer", "number", "boolean", "null":
	default:
		b.problem(Error, where, fmt.Sprintf("unknown type %q", s.Type), n)
	}
	s.Format, s.Pattern, s.Description = n.Get("format").Str(), n.Get("pattern").Str(), n.Get("description").Str()
	s.Nullable = s.Nullable || n.Get("nullable").Bool()
	s.ReadOnly, s.WriteOnly, s.Deprecated = n.Get("readOnly").Bool(), n.Get("writeOnly").Bool(), n.Get("deprecated").Bool()
	if s.Pattern != "" {
		if _, err := regexp.Compile(s.Pattern); err != nil {
			b.problem(Warning, where, fmt.Sprintf("pattern %q is not a valid regular expression here", s.Pattern), n)
		}
	}
	for _, e := range items(n.Get("enum")) {
		s.Enum = append(s.Enum, e.Any())
	}
	if props := n.Get("properties"); props != nil && props.Kind == yaml.Map {
		for i, name := range props.Keys {
			s.Props = append(s.Props, &Prop{Name: name, Schema: sub("properties."+name, props.Vals[i])})
		}
	}
	for _, r := range items(n.Get("required")) {
		s.Required = append(s.Required, r.Str())
		if len(s.Props) > 0 && s.Prop(r.Str()) == nil && n.Get("allOf") == nil {
			b.problem(Warning, where, fmt.Sprintf("required property %q is not defined", r.Str()), n)
		}
	}
	s.Items = sub("items", n.Get("items"))
	if s.Type == "array" && s.Items == nil {
		b.problem(Warning, where, "array without items", n)
	}
	if ap := n.Get("additionalProperties"); ap != nil {
		if ap.Kind == yaml.Scalar {
			s.NoExtra = ap.Tag == yaml.Bool && ap.Value == "false"
		} else {
			s.Extra = sub("additionalProperties", ap)
		}
	}
	for _, k := range []string{"oneOf", "anyOf", "allOf"} {
		var list []*Schema
		for i, x := range items(n.Get(k)) {
			list = append(list, sub(fmt.Sprintf("%s[%d]", k, i), x))
		}
		switch k {
		case "oneOf":
			s.OneOf = list
		case "anyOf":
			s.AnyOf = list
		default:
			s.AllOf = list
		}
	}
	num := func(k string) *float64 {
		if v, ok := n.Get(k).Float(); ok {
			return &v
		}
		return nil
	}
	in := func(k string) *int {
		if v, ok := n.Get(k).Float(); ok {
			i := int(v)
			return &i
		}
		return nil
	}
	s.Min, s.Max = num("minimum"), num("maximum")
	// 3.0 writes exclusiveMinimum: true; 3.1 writes the bound itself.
	if x := n.Get("exclusiveMinimum"); x != nil {
		if v, ok := x.Float(); ok {
			s.Min, s.ExclMin = &v, true
		} else {
			s.ExclMin = x.Bool()
		}
	}
	if x := n.Get("exclusiveMaximum"); x != nil {
		if v, ok := x.Float(); ok {
			s.Max, s.ExclMax = &v, true
		} else {
			s.ExclMax = x.Bool()
		}
	}
	s.MinLen, s.MaxLen, s.MinItems, s.MaxItems = in("minLength"), in("maxLength"), in("minItems"), in("maxItems")
	s.Default, s.Example = n.Get("default").Any(), n.Get("example").Any()
	if s.Example == nil {
		if ex := items(n.Get("examples")); len(ex) > 0 {
			s.Example = ex[0].Any()
		}
	}
}

// Describe writes a short type description: "string(date-time)",
// "array of Item", "Item", "object".
func Describe(s *Schema) string {
	if s == nil {
		return "any"
	}
	if s.Name != "" {
		return s.Name
	}
	var t string
	switch {
	case s.Type == "array":
		t = "array of " + Describe(s.Items)
	case s.Type != "" && s.Format != "":
		t = s.Type + "(" + s.Format + ")"
	case s.Type != "":
		t = s.Type
	case len(s.OneOf) > 0:
		t = "one of " + joinDescribe(s.OneOf)
	case len(s.AnyOf) > 0:
		t = "any of " + joinDescribe(s.AnyOf)
	case len(s.AllOf) == 1:
		t = Describe(s.AllOf[0])
	case len(s.AllOf) > 0:
		t = "all of " + joinDescribe(s.AllOf)
	case len(s.Props) > 0:
		t = "object"
	default:
		t = "any"
	}
	if s.Nullable {
		t += "?"
	}
	return t
}

func joinDescribe(ss []*Schema) string {
	parts := make([]string, len(ss))
	for i, s := range ss {
		parts[i] = Describe(s)
	}
	return strings.Join(parts, " | ")
}

// Flatten merges allOf members into one object schema, which is how both
// the diff and the mock read them. Other schemas are returned unchanged.
func Flatten(s *Schema) *Schema {
	if s == nil || len(s.AllOf) == 0 {
		return s
	}
	out := *s
	out.AllOf = nil
	out.Props = append([]*Prop(nil), s.Props...)
	out.Required = append([]string(nil), s.Required...)
	seen := map[*Schema]bool{s: true}
	var merge func(x *Schema)
	merge = func(x *Schema) {
		if x == nil || seen[x] {
			return
		}
		seen[x] = true
		for _, a := range x.AllOf {
			merge(a)
		}
		if out.Type == "" {
			out.Type = x.Type
		}
		for _, p := range x.Props {
			if out.Prop(p.Name) == nil {
				out.Props = append(out.Props, p)
			}
		}
		for _, r := range x.Required {
			if !out.IsRequired(r) {
				out.Required = append(out.Required, r)
			}
		}
		if out.Items == nil {
			out.Items = x.Items
		}
		if len(out.Enum) == 0 {
			out.Enum = x.Enum
		}
		if out.Format == "" {
			out.Format = x.Format
		}
	}
	for _, a := range s.AllOf {
		merge(a)
	}
	if len(s.AllOf) == 1 && len(s.Props) == 0 && s.Type == "" && s.AllOf[0].Name != "" {
		out.Name = s.AllOf[0].Name
	}
	return &out
}
