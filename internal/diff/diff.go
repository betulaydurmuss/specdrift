// Package diff compares two versions of an API description and classifies
// every change by what it does to existing clients.
//
// The same schema change can be harmless in one direction and breaking in
// the other: a new required property breaks clients that send requests,
// while a removed property breaks clients that read responses. Each
// comparison therefore knows whether it is looking at a request or a
// response.
package diff

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/betulaydurmuss/specdrift/internal/spec"
)

// Levels, most serious first.
const (
	Breaking = "breaking"
	Warning  = "warning"
	Info     = "info"
)

// Change is one difference.
type Change struct {
	Level   string `json:"level"`
	Code    string `json:"code"`
	Op      string `json:"operation,omitempty"`
	Where   string `json:"where,omitempty"`
	Message string `json:"message"`
	Old     string `json:"old,omitempty"`
	New     string `json:"new,omitempty"`
}

// Side describes one of the two versions.
type Side struct {
	Source  string `json:"source"`
	Title   string `json:"title"`
	Version string `json:"version"`
	Ops     int    `json:"operations"`
}

// Report is the result of a comparison.
type Report struct {
	Old     Side     `json:"old"`
	New     Side     `json:"new"`
	Changes []Change `json:"changes"`
	// Touched counts operations with at least one change, including added
	// and removed ones.
	Touched int `json:"operations_changed"`
}

// Count returns how many changes have a level.
func (r *Report) Count(level string) int {
	n := 0
	for _, c := range r.Changes {
		if c.Level == level {
			n++
		}
	}
	return n
}

// ByOp groups changes by operation in report order; changes that belong to
// no operation are under "".
func (r *Report) ByOp() ([]string, map[string][]Change) {
	var order []string
	groups := map[string][]Change{}
	for _, c := range r.Changes {
		if _, ok := groups[c.Op]; !ok {
			order = append(order, c.Op)
		}
		groups[c.Op] = append(groups[c.Op], c)
	}
	return order, groups
}

type direction int

const (
	request direction = iota
	response
)

type cmp struct {
	out  []Change
	op   string
	seen map[[2]*spec.Schema]bool
}

func (c *cmp) add(level, code, where, format string, a ...any) {
	c.out = append(c.out, Change{Level: level, Code: code, Op: c.op, Where: where, Message: fmt.Sprintf(format, a...)})
}

func (c *cmp) addValues(level, code, where, old, new, format string, a ...any) {
	c.add(level, code, where, format, a...)
	c.out[len(c.out)-1].Old, c.out[len(c.out)-1].New = old, new
}

// Compare lists what changed from a to b.
func Compare(a, b *spec.Spec) *Report {
	r := &Report{
		Old: Side{a.Source, a.Title, a.Version, len(a.Ops)},
		New: Side{b.Source, b.Title, b.Version, len(b.Ops)},
	}
	c := &cmp{}
	if a.Version != b.Version {
		c.addValues(Info, "version-changed", "info.version", a.Version, b.Version, "version %s becomes %s", orDash(a.Version), orDash(b.Version))
	}
	if a.Title != b.Title {
		c.addValues(Info, "title-changed", "info.title", a.Title, b.Title, "title changed")
	}
	for _, s := range a.Servers {
		if !contains(b.Servers, s) {
			c.addValues(Warning, "server-removed", "servers", s, "", "server %s removed", s)
		}
	}
	for _, s := range b.Servers {
		if !contains(a.Servers, s) {
			c.addValues(Info, "server-added", "servers", "", s, "server %s added", s)
		}
	}
	keys := map[string]bool{}
	var order []string
	for _, op := range a.Ops {
		if !keys[op.Key()] {
			keys[op.Key()] = true
			order = append(order, op.Key())
		}
	}
	for _, op := range b.Ops {
		if !keys[op.Key()] {
			keys[op.Key()] = true
			order = append(order, op.Key())
		}
	}
	for _, k := range order {
		method, path, _ := strings.Cut(k, " ")
		oa, ob := a.Op(method, path), b.Op(method, path)
		before := len(c.out)
		switch {
		case ob == nil:
			c.op = oa.Title()
			lv := Breaking
			if oa.Deprecated {
				lv = Warning // it was announced
			}
			c.add(lv, "endpoint-removed", "", "endpoint removed%s", map[bool]string{true: " after being deprecated", false: ""}[oa.Deprecated])
		case oa == nil:
			c.op = ob.Title()
			c.add(Info, "endpoint-added", "", "new endpoint%s", summary(ob))
		default:
			c.op = ob.Title()
			c.operation(oa, ob)
		}
		if len(c.out) > before {
			r.Touched++
		}
	}
	r.Changes = c.out
	if r.Changes == nil {
		r.Changes = []Change{}
	}
	rank := map[string]int{Breaking: 0, Warning: 1, Info: 2}
	sort.SliceStable(r.Changes, func(i, j int) bool { return rank[r.Changes[i].Level] < rank[r.Changes[j].Level] })
	return r
}

func summary(op *spec.Op) string {
	if op.Summary != "" {
		return ": " + op.Summary
	}
	return ""
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

func (c *cmp) operation(a, b *spec.Op) {
	if !a.Deprecated && b.Deprecated {
		c.add(Warning, "endpoint-deprecated", "", "endpoint deprecated")
	}
	if a.Deprecated && !b.Deprecated {
		c.add(Info, "endpoint-undeprecated", "", "endpoint no longer deprecated")
	}
	if a.ID != b.ID && a.ID != "" {
		c.addValues(Warning, "operation-id-changed", "operationId", a.ID, b.ID, "operationId %s becomes %s; generated clients rename the method", a.ID, orDash(b.ID))
	}
	if a.Path != b.Path {
		c.addValues(Info, "path-param-renamed", "path", a.Path, b.Path, "path parameters renamed")
	}
	c.params(a, b)
	c.body(a.Body, b.Body)
	c.responses(a.Responses, b.Responses)
}

func paramKey(op *spec.Op, p *spec.Param) string {
	if p.In == "path" {
		// Path parameters are matched by position, not by name.
		for i, n := range spec.PathParams(op.Path) {
			if n == p.Name {
				return fmt.Sprintf("path#%d", i)
			}
		}
	}
	return p.In + ":" + strings.ToLower(p.Name)
}

func (c *cmp) params(a, b *spec.Op) {
	old := map[string]*spec.Param{}
	for _, p := range a.Params {
		old[paramKey(a, p)] = p
	}
	seen := map[string]bool{}
	for _, p := range b.Params {
		k := paramKey(b, p)
		seen[k] = true
		where := p.In + " parameter " + p.Name
		q := old[k]
		if q == nil {
			if p.Required {
				c.add(Breaking, "param-required-added", where, "new required %s parameter %q", p.In, p.Name)
			} else {
				c.add(Info, "param-added", where, "new optional %s parameter %q", p.In, p.Name)
			}
			continue
		}
		if !q.Required && p.Required {
			c.add(Breaking, "param-now-required", where, "%s parameter %q is now required", p.In, p.Name)
		}
		if q.Required && !p.Required {
			c.add(Info, "param-now-optional", where, "%s parameter %q is now optional", p.In, p.Name)
		}
		if !q.Deprecated && p.Deprecated {
			c.add(Warning, "param-deprecated", where, "%s parameter %q deprecated", p.In, p.Name)
		}
		c.schema(q.Schema, p.Schema, request, where)
	}
	for _, q := range a.Params {
		if !seen[paramKey(a, q)] {
			c.add(Warning, "param-removed", q.In+" parameter "+q.Name, "%s parameter %q removed; clients that send it may be rejected or ignored", q.In, q.Name)
		}
	}
}

func (c *cmp) body(a, b *spec.Body) {
	switch {
	case a == nil && b == nil:
		return
	case a == nil:
		if b.Required {
			c.add(Breaking, "body-required-added", "request body", "request body is now required")
		} else {
			c.add(Info, "body-added", "request body", "optional request body added")
		}
		return
	case b == nil:
		c.add(Warning, "body-removed", "request body", "request body removed; clients still sending one may be rejected")
		return
	}
	if !a.Required && b.Required {
		c.add(Breaking, "body-now-required", "request body", "request body is now required")
	}
	c.media(a.Content, b.Content, request, "request body")
}

func (c *cmp) media(a, b []*spec.Media, dir direction, where string) {
	for _, ma := range a {
		var mb *spec.Media
		for _, x := range b {
			if x.Type == ma.Type {
				mb = x
			}
		}
		if mb == nil {
			if dir == request {
				c.add(Breaking, "media-type-removed", where, "%s no longer accepted", ma.Type)
			} else {
				c.add(Breaking, "media-type-removed", where, "%s no longer returned", ma.Type)
			}
			continue
		}
		c.schema(ma.Schema, mb.Schema, dir, where)
	}
	for _, mb := range b {
		found := false
		for _, x := range a {
			if x.Type == mb.Type {
				found = true
			}
		}
		if !found {
			c.add(Info, "media-type-added", where, "%s added", mb.Type)
		}
	}
}

func success(code string) bool { return strings.HasPrefix(code, "2") || strings.EqualFold(code, "2XX") }

func (c *cmp) responses(a, b []*spec.Response) {
	for _, ra := range a {
		var rb *spec.Response
		for _, x := range b {
			if x.Code == ra.Code {
				rb = x
			}
		}
		where := "response " + ra.Code
		if rb == nil {
			if success(ra.Code) {
				c.add(Breaking, "response-removed", where, "success response %s removed", ra.Code)
			} else {
				c.add(Info, "response-removed", where, "response %s no longer documented", ra.Code)
			}
			continue
		}
		c.media(ra.Content, rb.Content, response, where)
		for _, h := range ra.Headers {
			found := false
			for _, x := range rb.Headers {
				if strings.EqualFold(x.Name, h.Name) {
					found = true
					c.schema(h.Schema, x.Schema, response, where+" header "+h.Name)
				}
			}
			if !found {
				c.add(Breaking, "header-removed", where+" header "+h.Name, "response header %s removed", h.Name)
			}
		}
		for _, h := range rb.Headers {
			found := false
			for _, x := range ra.Headers {
				if strings.EqualFold(x.Name, h.Name) {
					found = true
				}
			}
			if !found {
				c.add(Info, "header-added", where+" header "+h.Name, "response header %s added", h.Name)
			}
		}
	}
	for _, rb := range b {
		found := false
		for _, x := range a {
			if x.Code == rb.Code {
				found = true
			}
		}
		if !found {
			lv := Info
			if success(rb.Code) {
				lv = Warning // a client may only expect the old success code
			}
			c.add(lv, "response-added", "response "+rb.Code, "response %s added", rb.Code)
		}
	}
}

// schema compares two schemas in one direction. where names the place in
// the operation; property paths are appended to it.
func (c *cmp) schema(a, b *spec.Schema, dir direction, where string) {
	if a == nil || b == nil {
		if a != nil && b == nil && dir == response {
			c.add(Warning, "schema-removed", where, "schema no longer described")
		}
		return
	}
	if c.seen == nil {
		c.seen = map[[2]*spec.Schema]bool{}
	}
	key := [2]*spec.Schema{a, b}
	if c.seen[key] {
		return
	}
	c.seen[key] = true
	defer delete(c.seen, key)

	fa, fb := spec.Flatten(a), spec.Flatten(b)
	if fa.Type != fb.Type && fa.Type != "" && fb.Type != "" {
		widened := fa.Type == "integer" && fb.Type == "number"
		narrowed := fa.Type == "number" && fb.Type == "integer"
		switch {
		case dir == request && widened, dir == response && narrowed:
			c.addValues(Info, "type-changed", where, fa.Type, fb.Type, "type %s becomes %s", fa.Type, fb.Type)
		default:
			c.addValues(Breaking, "type-changed", where, fa.Type, fb.Type, "type %s becomes %s", fa.Type, fb.Type)
		}
		return
	}
	if fa.Format != fb.Format && fb.Format != "" {
		c.addValues(Warning, "format-changed", where, fa.Format, fb.Format, "format %s becomes %s", orDash(fa.Format), fb.Format)
	}
	if fa.Nullable != fb.Nullable {
		switch {
		case dir == response && fb.Nullable:
			c.add(Breaking, "now-nullable", where, "may now be null")
		case dir == request && !fb.Nullable:
			c.add(Breaking, "no-longer-nullable", where, "null is no longer accepted")
		case fb.Nullable:
			c.add(Info, "nullable-changed", where, "now accepts null")
		default:
			c.add(Info, "nullable-changed", where, "is never null any more")
		}
	}
	if !fa.Deprecated && fb.Deprecated {
		c.add(Warning, "deprecated", where, "deprecated")
	}
	c.enum(fa, fb, dir, where)
	c.bounds(fa, fb, dir, where)
	c.props(fa, fb, dir, where)
	if fa.Items != nil || fb.Items != nil {
		c.schema(fa.Items, fb.Items, dir, sub(where, "[]"))
	}
	if fa.Extra != nil && fb.Extra != nil {
		c.schema(fa.Extra, fb.Extra, dir, sub(where, "{*}"))
	}
	if !fa.NoExtra && fb.NoExtra && dir == request {
		c.add(Breaking, "extra-properties-refused", where, "unknown properties are now refused")
	}
	if n, m := len(fa.OneOf)+len(fa.AnyOf), len(fb.OneOf)+len(fb.AnyOf); n != m && n+m > 0 {
		lv := Warning
		if dir == request && m < n || dir == response && m > n {
			lv = Breaking
		}
		c.addValues(lv, "variants-changed", where, fmt.Sprint(n), fmt.Sprint(m), "%d alternatives become %d", n, m)
	}
}

func (c *cmp) enum(a, b *spec.Schema, dir direction, where string) {
	if len(a.Enum) == 0 && len(b.Enum) == 0 {
		return
	}
	if len(a.Enum) == 0 {
		lv := Info
		if dir == request {
			lv = Breaking
		}
		c.add(lv, "enum-added", where, "now limited to %s", list(b.Enum))
		return
	}
	if len(b.Enum) == 0 {
		lv := Info
		if dir == response {
			lv = Warning
		}
		c.add(lv, "enum-removed", where, "no longer limited to a list of values")
		return
	}
	var gone, added []any
	for _, v := range a.Enum {
		if !has(b.Enum, v) {
			gone = append(gone, v)
		}
	}
	for _, v := range b.Enum {
		if !has(a.Enum, v) {
			added = append(added, v)
		}
	}
	if len(gone) > 0 {
		lv := Info
		if dir == request {
			lv = Breaking
		}
		c.add(lv, "enum-value-removed", where, "%s no longer allowed", list(gone))
	}
	if len(added) > 0 {
		lv := Info
		if dir == response {
			lv = Warning // clients switching on the value meet one they do not know
		}
		c.add(lv, "enum-value-added", where, "new value %s", list(added))
	}
}

func has(vs []any, v any) bool {
	for _, x := range vs {
		if fmt.Sprint(x) == fmt.Sprint(v) {
			return true
		}
	}
	return false
}

func list(vs []any) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = fmt.Sprintf("%q", fmt.Sprint(v))
	}
	return strings.Join(parts, ", ")
}

// bounds flags tighter limits on requests. On responses a tighter limit
// only promises clients less variety, so it is information.
func (c *cmp) bounds(a, b *spec.Schema, dir direction, where string) {
	tight := func(code, what, old, new string) {
		lv := Info
		if dir == request {
			lv = Breaking
		}
		c.addValues(lv, code, where, old, new, "%s tightened from %s to %s", what, old, new)
	}
	loose := func(code, what, old, new string) {
		c.addValues(Info, code, where, old, new, "%s relaxed from %s to %s", what, old, new)
	}
	f := func(p *float64) string {
		if p == nil {
			return "none"
		}
		return trimFloat(*p)
	}
	lo := func(p *float64) float64 {
		if p == nil {
			return math.Inf(-1)
		}
		return *p
	}
	hi := func(p *float64) float64 {
		if p == nil {
			return math.Inf(1)
		}
		return *p
	}
	if x, y := lo(a.Min), lo(b.Min); y > x {
		tight("minimum-raised", "minimum", f(a.Min), f(b.Min))
	} else if y < x {
		loose("minimum-lowered", "minimum", f(a.Min), f(b.Min))
	}
	if x, y := hi(a.Max), hi(b.Max); y < x {
		tight("maximum-lowered", "maximum", f(a.Max), f(b.Max))
	} else if y > x {
		loose("maximum-raised", "maximum", f(a.Max), f(b.Max))
	}
	ip := func(p *int) *float64 {
		if p == nil {
			return nil
		}
		v := float64(*p)
		return &v
	}
	if x, y := lo(ip(a.MinLen)), lo(ip(b.MinLen)); y > x {
		tight("min-length-raised", "minLength", f(ip(a.MinLen)), f(ip(b.MinLen)))
	}
	if x, y := hi(ip(a.MaxLen)), hi(ip(b.MaxLen)); y < x {
		tight("max-length-lowered", "maxLength", f(ip(a.MaxLen)), f(ip(b.MaxLen)))
	} else if y > x {
		loose("max-length-raised", "maxLength", f(ip(a.MaxLen)), f(ip(b.MaxLen)))
	}
	if x, y := hi(ip(a.MaxItems)), hi(ip(b.MaxItems)); y < x {
		tight("max-items-lowered", "maxItems", f(ip(a.MaxItems)), f(ip(b.MaxItems)))
	}
	if a.Pattern != b.Pattern && b.Pattern != "" {
		lv := Info
		if dir == request {
			lv = Breaking
		}
		c.addValues(lv, "pattern-changed", where, a.Pattern, b.Pattern, "pattern changed")
	}
}

func trimFloat(v float64) string {
	if v == math.Trunc(v) && math.Abs(v) < 1e15 {
		return fmt.Sprintf("%d", int64(v))
	}
	return fmt.Sprint(v)
}

func (c *cmp) props(a, b *spec.Schema, dir direction, where string) {
	skip := func(s *spec.Schema) bool {
		return s != nil && (dir == request && s.ReadOnly || dir == response && s.WriteOnly)
	}
	for _, p := range a.Props {
		at := join(where, p.Name)
		q := b.Prop(p.Name)
		if skip(p.Schema) && (q == nil || skip(q)) {
			continue
		}
		if q == nil {
			if dir == response {
				c.add(Breaking, "property-removed", at, "property %q removed from the response", p.Name)
			} else {
				lv := Warning
				if b.NoExtra {
					lv = Breaking
				}
				c.add(lv, "property-removed", at, "property %q no longer accepted", p.Name)
			}
			continue
		}
		wasReq, isReq := a.IsRequired(p.Name), b.IsRequired(p.Name)
		switch {
		case !wasReq && isReq && dir == request:
			c.add(Breaking, "property-now-required", at, "property %q is now required", p.Name)
		case wasReq && !isReq && dir == response:
			c.add(Breaking, "property-now-optional", at, "property %q may now be missing", p.Name)
		case isReq && !wasReq:
			c.add(Info, "required-changed", at, "property %q is now always present", p.Name)
		case wasReq && !isReq:
			c.add(Info, "required-changed", at, "property %q is now optional", p.Name)
		}
		c.schema(p.Schema, q, dir, at)
	}
	for _, q := range b.Props {
		if a.Prop(q.Name) != nil || skip(q.Schema) {
			continue
		}
		at := join(where, q.Name)
		if dir == request && b.IsRequired(q.Name) {
			c.add(Breaking, "property-required-added", at, "new required property %q", q.Name)
		} else {
			c.add(Info, "property-added", at, "new property %q", q.Name)
		}
	}
}

func join(where, name string) string {
	if !strings.Contains(where, ": ") {
		return where + ": " + name
	}
	return where + "." + name
}

// sub appends an item or map marker to a property path.
func sub(where, mark string) string {
	if !strings.Contains(where, ": ") {
		return where + ": " + mark
	}
	return where + mark
}
