// Package mock serves an API description as a working fake: it routes
// requests to operations, checks them against the description and answers
// with examples or invented values that fit the response schema.
package mock

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/betulaydurmuss/specdrift/internal/spec"
)

// Entry records one request the mock answered.
type Entry struct {
	ID       int64         `json:"id"`
	Time     time.Time     `json:"time"`
	Method   string        `json:"method"`
	Path     string        `json:"path"`
	Query    string        `json:"query,omitempty"`
	Op       string        `json:"operation,omitempty"`
	Status   int           `json:"status"`
	Source   string        `json:"source"` // example, generated, validation, routing
	Took     time.Duration `json:"took"`
	Problems []string      `json:"problems,omitempty"`
}

// Options configure a mock.
type Options struct {
	// Validate refuses requests that do not match the description.
	Validate bool
	// Delay is added to every response.
	Delay time.Duration
	// Keep is how many entries the log holds.
	Keep int
	Now  func() time.Time
}

// Mock is an http.Handler serving one description. Swap replaces the
// description while it runs.
type Mock struct {
	opt Options

	mu     sync.RWMutex
	spec   *spec.Spec
	routes []route
	base   []string

	logMu sync.Mutex
	log   []Entry
	next  int64
	subs  map[chan Entry]struct{}
}

type route struct {
	op    *spec.Op
	re    *regexp.Regexp
	names []string
	fixed int // literal characters, to prefer /items/bulk over /items/{id}
}

// MaxBody is the largest request body the mock reads.
const MaxBody = 1 << 20

// New builds a mock for s.
func New(s *spec.Spec, opt Options) *Mock {
	if opt.Keep <= 0 {
		opt.Keep = 500
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	m := &Mock{opt: opt, subs: map[chan Entry]struct{}{}}
	m.Swap(s)
	return m
}

// Swap serves a new description from now on.
func (m *Mock) Swap(s *spec.Spec) {
	var routes []route
	for _, op := range s.Ops {
		expr := "^"
		fixed := 0
		var names []string
		rest := op.Path
		for {
			i := strings.IndexByte(rest, '{')
			if i < 0 {
				expr += regexp.QuoteMeta(rest)
				fixed += len(rest)
				break
			}
			j := strings.IndexByte(rest[i:], '}')
			if j < 0 {
				expr += regexp.QuoteMeta(rest)
				break
			}
			expr += regexp.QuoteMeta(rest[:i]) + "([^/]+)"
			fixed += i
			names = append(names, rest[i+1:i+j])
			rest = rest[i+j+1:]
		}
		re, err := regexp.Compile(expr + "/?$")
		if err != nil {
			continue
		}
		routes = append(routes, route{op: op, re: re, names: names, fixed: fixed})
	}
	sort.SliceStable(routes, func(i, j int) bool { return routes[i].fixed > routes[j].fixed })
	var base []string
	for _, sv := range s.Servers {
		if u, err := url.Parse(sv); err == nil && u.Path != "" && u.Path != "/" {
			base = append(base, strings.TrimSuffix(u.Path, "/"))
		}
	}
	m.mu.Lock()
	m.spec, m.routes, m.base = s, routes, base
	m.mu.Unlock()
}

// Spec is the description being served.
func (m *Mock) Spec() *spec.Spec {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.spec
}

func (m *Mock) match(method, path string) (*spec.Op, map[string]string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	candidates := []string{path}
	for _, b := range m.base {
		if rest, ok := strings.CutPrefix(path, b); ok && (rest == "" || rest[0] == '/') {
			candidates = append(candidates, rest)
		}
	}
	pathMatched := false
	for _, p := range candidates {
		for _, r := range m.routes {
			sub := r.re.FindStringSubmatch(p)
			if sub == nil {
				continue
			}
			pathMatched = true
			if r.op.Method != method {
				continue
			}
			params := map[string]string{}
			for i, n := range r.names {
				v, err := url.PathUnescape(sub[i+1])
				if err != nil {
					v = sub[i+1]
				}
				params[n] = v
			}
			return r.op, params, true
		}
	}
	return nil, nil, pathMatched
}

func (m *Mock) allowed(path string) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []string
	for _, r := range m.routes {
		if r.re.MatchString(path) {
			out = append(out, r.op.Method)
		}
	}
	return out
}

func (m *Mock) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := m.opt.Now()
	e := Entry{Time: start, Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery}
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("X-Mock", "specdrift")
	if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
		h.Set("Access-Control-Allow-Methods", strings.Join(spec.Methods, ", "))
		h.Set("Access-Control-Allow-Headers", r.Header.Get("Access-Control-Request-Headers"))
		w.WriteHeader(http.StatusNoContent)
		return
	}
	op, params, pathMatched := m.match(r.Method, r.URL.Path)
	switch {
	case op == nil && pathMatched:
		e.Status, e.Source = http.StatusMethodNotAllowed, "routing"
		h.Set("Allow", strings.Join(m.allowed(r.URL.Path), ", "))
		e.Problems = []string{r.Method + " is not described for this path"}
		m.problem(w, e.Status, "method not allowed", e.Problems)
	case op == nil:
		e.Status, e.Source = http.StatusNotFound, "routing"
		e.Problems = []string{"no operation matches " + r.URL.Path}
		m.problem(w, e.Status, "no such route", e.Problems)
	default:
		e.Op = op.Title()
		var problems []string
		if m.opt.Validate {
			problems = m.check(r, op, params)
		}
		if len(problems) > 0 {
			e.Status, e.Source, e.Problems = http.StatusBadRequest, "validation", problems
			m.problem(w, e.Status, "request does not match the description", problems)
			break
		}
		if m.opt.Delay > 0 {
			select {
			case <-time.After(m.opt.Delay):
			case <-r.Context().Done():
			}
		}
		e.Status, e.Source = m.respond(w, r, op)
	}
	e.Took = m.opt.Now().Sub(start)
	m.record(e)
}

func (m *Mock) problem(w http.ResponseWriter, code int, title string, problems []string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"title": title, "status": code, "problems": problems})
}

// check validates parameters and the body.
func (m *Mock) check(r *http.Request, op *spec.Op, path map[string]string) []string {
	var out []string
	q := r.URL.Query()
	for _, p := range op.Params {
		var raw []string
		switch p.In {
		case "path":
			if v, ok := path[p.Name]; ok {
				raw = []string{v}
			}
		case "query":
			raw = q[p.Name]
		case "header":
			raw = r.Header.Values(p.Name)
		case "cookie":
			if c, err := r.Cookie(p.Name); err == nil {
				raw = []string{c.Value}
			}
		}
		where := p.In + " " + p.Name
		if len(raw) == 0 {
			if p.Required {
				out = append(out, where+": required parameter is missing")
			}
			continue
		}
		v, msg := Coerce(raw, p.Schema)
		if msg != "" {
			out = append(out, where+": "+msg)
			continue
		}
		out = append(out, Validate(v, p.Schema, true, where)...)
	}
	if op.Body == nil {
		return out
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, MaxBody+1))
	if err != nil {
		return append(out, "body: "+err.Error())
	}
	if len(body) > MaxBody {
		return append(out, "body: larger than 1 MB")
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		if op.Body.Required {
			out = append(out, "body: a request body is required")
		}
		return out
	}
	ct := r.Header.Get("Content-Type")
	media := pickMedia(op.Body.Content, ct)
	if media == nil {
		var types []string
		for _, c := range op.Body.Content {
			types = append(types, c.Type)
		}
		return append(out, fmt.Sprintf("body: content type %q is not one of %s", ct, strings.Join(types, ", ")))
	}
	if !strings.Contains(media.Type, "json") {
		return out
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return append(out, "body: not valid JSON: "+err.Error())
	}
	return append(out, Validate(v, media.Schema, true, "body")...)
}

func pickMedia(content []*spec.Media, ct string) *spec.Media {
	mt := strings.TrimSpace(strings.Split(ct, ";")[0])
	for _, c := range content {
		if strings.EqualFold(c.Type, mt) {
			return c
		}
	}
	for _, c := range content {
		if c.Type == "*/*" || strings.HasSuffix(c.Type, "/*") && strings.HasPrefix(mt, strings.TrimSuffix(c.Type, "*")) {
			return c
		}
	}
	if mt == "" && len(content) > 0 {
		return content[0]
	}
	return nil
}

// Prefer reads "Prefer: code=404, example=empty" to choose a response.
func Prefer(h http.Header) (code, example string) {
	for _, v := range h.Values("Prefer") {
		for _, part := range strings.Split(v, ",") {
			k, val, _ := strings.Cut(strings.TrimSpace(part), "=")
			switch strings.ToLower(k) {
			case "code":
				code = strings.Trim(val, `"`)
			case "example":
				example = strings.Trim(val, `"`)
			}
		}
	}
	return code, example
}

func (m *Mock) respond(w http.ResponseWriter, r *http.Request, op *spec.Op) (int, string) {
	wantCode, wantExample := Prefer(r.Header)
	resp := choose(op.Responses, wantCode)
	if resp == nil {
		m.problem(w, http.StatusNotImplemented, "the operation describes no response", nil)
		return http.StatusNotImplemented, "routing"
	}
	code, err := strconv.Atoi(resp.Code)
	if err != nil {
		code = http.StatusOK
		if c := resp.Code; len(c) == 3 && strings.EqualFold(c[1:], "XX") {
			code, _ = strconv.Atoi(c[:1] + "00")
		}
	}
	g := NewGenerator(r.Method+" "+r.URL.String(), m.opt.Now())
	for _, hd := range resp.Headers {
		w.Header().Set(hd.Name, fmt.Sprint(g.Value(hd.Schema, hd.Name)))
	}
	if len(resp.Content) == 0 || code == http.StatusNoContent || r.Method == http.MethodHead {
		w.WriteHeader(code)
		return code, "example"
	}
	media := pickResponseMedia(resp.Content, r.Header.Get("Accept"))
	body, source := Body(media, wantExample, g)
	w.Header().Set("Content-Type", media.Type)
	w.WriteHeader(code)
	if s, ok := body.(string); ok && !strings.Contains(media.Type, "json") {
		_, _ = io.WriteString(w, s)
		return code, source
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(body)
	return code, source
}

func choose(rs []*spec.Response, want string) *spec.Response {
	if want != "" {
		for _, r := range rs {
			if r.Code == want {
				return r
			}
		}
	}
	var best *spec.Response
	for _, r := range rs {
		if strings.HasPrefix(r.Code, "2") && (best == nil || r.Code < best.Code) {
			best = r
		}
	}
	if best == nil {
		for _, r := range rs {
			if r.Code == "default" {
				return r
			}
		}
		if len(rs) > 0 {
			return rs[0]
		}
	}
	return best
}

func pickResponseMedia(content []*spec.Media, accept string) *spec.Media {
	for _, part := range strings.Split(accept, ",") {
		if m := pickMedia(content, part); m != nil && strings.TrimSpace(part) != "" && !strings.HasPrefix(strings.TrimSpace(part), "*/*") {
			return m
		}
	}
	for _, c := range content {
		if strings.Contains(c.Type, "json") {
			return c
		}
	}
	return content[0]
}

// Body picks a response body: a named example, the media example, the
// first named example, then a value invented from the schema.
func Body(media *spec.Media, name string, g *Generator) (any, string) {
	if name != "" {
		if v, ok := media.Examples[name]; ok {
			return v, "example"
		}
	}
	if media.Example != nil {
		return media.Example, "example"
	}
	if len(media.Examples) > 0 {
		keys := make([]string, 0, len(media.Examples))
		for k := range media.Examples {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return media.Examples[keys[0]], "example"
	}
	return g.Value(media.Schema, ""), "generated"
}

func (m *Mock) record(e Entry) {
	m.logMu.Lock()
	defer m.logMu.Unlock()
	m.next++
	e.ID = m.next
	m.log = append(m.log, e)
	if len(m.log) > m.opt.Keep {
		m.log = append([]Entry(nil), m.log[len(m.log)-m.opt.Keep:]...)
	}
	for ch := range m.subs {
		select {
		case ch <- e:
		default:
		}
	}
}

// Log returns up to n of the newest entries, newest first.
func (m *Mock) Log(n int) []Entry {
	m.logMu.Lock()
	defer m.logMu.Unlock()
	if n <= 0 || n > len(m.log) {
		n = len(m.log)
	}
	out := make([]Entry, 0, n)
	for i := len(m.log) - 1; i >= len(m.log)-n; i-- {
		out = append(out, m.log[i])
	}
	return out
}

// Subscribe returns new entries as they are recorded.
func (m *Mock) Subscribe() (<-chan Entry, func()) {
	ch := make(chan Entry, 64)
	m.logMu.Lock()
	m.subs[ch] = struct{}{}
	m.logMu.Unlock()
	return ch, func() {
		m.logMu.Lock()
		defer m.logMu.Unlock()
		if _, ok := m.subs[ch]; ok {
			delete(m.subs, ch)
			close(ch)
		}
	}
}
