// Package server hosts the panel: a JSON API over the editions, the mock
// under /mock/, a server-sent event stream and the embedded UI.
package server

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/betulaydurmuss/specdrift/internal/diff"
	"github.com/betulaydurmuss/specdrift/internal/mock"
	"github.com/betulaydurmuss/specdrift/internal/news"
	"github.com/betulaydurmuss/specdrift/internal/spec"
)

// Meta describes the running instance to the panel.
type Meta struct {
	Version  string    `json:"version"`
	Started  time.Time `json:"started"`
	Mode     string    `json:"mode"`
	MockAddr string    `json:"mock_addr,omitempty"`
	Validate bool      `json:"validate"`
}

// Options configure New.
type Options struct {
	Editions *Editions
	Mock     *mock.Mock
	Log      *slog.Logger
	// Token, when set, must accompany every API and mock request as a
	// bearer token or a token query parameter.
	Token     string
	Meta      Meta
	Heartbeat time.Duration
	Now       func() time.Time
}

// Server is an http.Handler.
type Server struct {
	opt Options
	mux *http.ServeMux
}

// New wires the routes.
func New(opt Options) *Server {
	if opt.Heartbeat <= 0 {
		opt.Heartbeat = 15 * time.Second
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	s := &Server{opt: opt, mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	s.mux.Handle("GET /api/meta", s.guard(func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, s.opt.Meta) }))
	s.mux.Handle("GET /api/editions", s.guard(s.editions))
	s.mux.Handle("GET /api/compare", s.guard(s.compare))
	s.mux.Handle("GET /api/surface", s.guard(s.surface))
	s.mux.Handle("GET /api/ops", s.guard(s.ops))
	s.mux.Handle("GET /api/op", s.guard(s.op))
	s.mux.Handle("GET /api/check", s.guard(s.check))
	s.mux.Handle("GET /api/wire", s.guard(s.wire))
	s.mux.Handle("GET /api/stream", s.guard(s.stream))
	if opt.Mock != nil {
		mh := s.guard(http.StripPrefix("/mock", opt.Mock).ServeHTTP)
		for _, m := range spec.Methods {
			s.mux.Handle(m+" /mock/", mh)
		}
	}
	s.mux.Handle("GET /", uiHandler())
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	if !strings.HasPrefix(r.URL.Path, "/mock/") {
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	}
	start := time.Now()
	s.mux.ServeHTTP(w, r)
	if s.opt.Log != nil && r.URL.Path != "/api/stream" {
		s.opt.Log.Debug("http", "method", r.Method, "path", r.URL.Path, "took", time.Since(start))
	}
}

func (s *Server) guard(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.opt.Token != "" {
			got := r.URL.Query().Get("token")
			if v, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
				got = v
			}
			if subtle.ConstantTimeCompare([]byte(got), []byte(s.opt.Token)) != 1 {
				w.Header().Set("WWW-Authenticate", `Bearer realm="specdrift"`)
				writeError(w, http.StatusUnauthorized, "missing or wrong token")
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		h(w, r)
	})
}

// EditionView summarises one edition.
type EditionView struct {
	Index      int       `json:"index"`
	Source     string    `json:"source"`
	Title      string    `json:"title"`
	Version    string    `json:"version"`
	OpenAPI    string    `json:"openapi"`
	Operations int       `json:"operations"`
	Schemas    int       `json:"schemas"`
	Errors     int       `json:"errors"`
	Warnings   int       `json:"warnings"`
	Loaded     time.Time `json:"loaded"`
	Err        string    `json:"error,omitempty"`
}

func (s *Server) editions(w http.ResponseWriter, _ *http.Request) {
	var out []EditionView
	for i, ed := range s.opt.Editions.List() {
		sp := ed.Spec
		out = append(out, EditionView{i, sp.Source, sp.Title, sp.Version, sp.OpenAPI, len(sp.Ops), len(sp.Schemas),
			sp.Count(spec.Error), sp.Count(spec.Warning), ed.Loaded, ed.Err})
	}
	writeJSON(w, http.StatusOK, nonNil(out))
}

// pair reads ?from= and ?to=, defaulting to the last two editions (or the
// only one, compared with itself).
func (s *Server) pair(r *http.Request) (int, int, error) {
	n := s.opt.Editions.Len()
	to := n - 1
	from := max(0, n-2)
	var err error
	if v := r.URL.Query().Get("to"); v != "" {
		if to, err = strconv.Atoi(v); err != nil || to < 0 || to >= n {
			return 0, 0, fmt.Errorf("no edition %q", v)
		}
		if r.URL.Query().Get("from") == "" {
			from = max(0, to-1)
		}
	}
	if v := r.URL.Query().Get("from"); v != "" {
		if from, err = strconv.Atoi(v); err != nil || from < 0 || from >= n {
			return 0, 0, fmt.Errorf("no edition %q", v)
		}
	}
	return from, to, nil
}

func (s *Server) compare(w http.ResponseWriter, r *http.Request) {
	from, to, err := s.pair(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	a, _ := s.opt.Editions.Get(from)
	b, _ := s.opt.Editions.Get(to)
	rep := diff.Compare(a, b)
	writeJSON(w, http.StatusOK, struct {
		From    int          `json:"from"`
		To      int          `json:"to"`
		Report  *diff.Report `json:"report"`
		Front   news.Front   `json:"front"`
		Summary string       `json:"summary"`
	}{from, to, rep, news.Write(rep), b.Description})
}

// SurfacePoint is one edition on the drift chart: how many operations it
// has and how they relate to the edition before it.
type SurfacePoint struct {
	Index     int    `json:"index"`
	Version   string `json:"version"`
	Same      int    `json:"unchanged"`
	Changed   int    `json:"changed"`
	Added     int    `json:"added"`
	Removed   int    `json:"removed"`
	Breaking  int    `json:"breaking"`
	Warnings  int    `json:"warnings"`
	Additions int    `json:"additions"`
}

func (s *Server) surface(w http.ResponseWriter, _ *http.Request) {
	list := s.opt.Editions.List()
	out := []SurfacePoint{}
	for i, ed := range list {
		p := SurfacePoint{Index: i, Version: ed.Spec.Version}
		if i == 0 {
			p.Added = len(ed.Spec.Ops)
			out = append(out, p)
			continue
		}
		rep := diff.Compare(list[i-1].Spec, ed.Spec)
		touched := map[string]bool{}
		for _, c := range rep.Changes {
			switch c.Code {
			case "endpoint-added":
				p.Added++
			case "endpoint-removed":
				p.Removed++
			default:
				if c.Op != "" {
					touched[c.Op] = true
				}
			}
		}
		p.Changed = len(touched)
		p.Same = len(ed.Spec.Ops) - p.Added - p.Changed
		p.Breaking, p.Warnings, p.Additions = rep.Count(diff.Breaking), rep.Count(diff.Warning), rep.Count(diff.Info)
		out = append(out, p)
	}
	writeJSON(w, http.StatusOK, out)
}

// OpBrief is an operation in the index.
type OpBrief struct {
	Method     string   `json:"method"`
	Path       string   `json:"path"`
	ID         string   `json:"operation_id,omitempty"`
	Summary    string   `json:"summary,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	Deprecated bool     `json:"deprecated,omitempty"`
	// Since is the first edition the operation appears in.
	Since   int    `json:"since"`
	Changes int    `json:"changes"`
	Level   string `json:"level,omitempty"`
}

func (s *Server) edition(r *http.Request) (*spec.Spec, int, error) {
	i := s.opt.Editions.Len() - 1
	if v := r.URL.Query().Get("edition"); v != "" {
		var err error
		if i, err = strconv.Atoi(v); err != nil {
			return nil, 0, fmt.Errorf("no edition %q", v)
		}
	}
	sp, ok := s.opt.Editions.Get(i)
	if !ok {
		return nil, 0, fmt.Errorf("no edition %d", i)
	}
	return sp, i, nil
}

func (s *Server) ops(w http.ResponseWriter, r *http.Request) {
	sp, i, err := s.edition(r)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	var changes map[string][]diff.Change
	if prev, ok := s.opt.Editions.Get(i - 1); ok && i > 0 {
		_, changes = diff.Compare(prev, sp).ByOp()
	}
	out := []OpBrief{}
	for _, op := range sp.Ops {
		b := OpBrief{Method: op.Method, Path: op.Path, ID: op.ID, Summary: op.Summary, Tags: op.Tags, Deprecated: op.Deprecated, Since: s.since(op, i)}
		if cs := changes[op.Title()]; len(cs) > 0 {
			b.Changes, b.Level = len(cs), cs[0].Level
		}
		out = append(out, b)
	}
	writeJSON(w, http.StatusOK, out)
}

// since walks back from edition i to the first edition that has op
// without a gap.
func (s *Server) since(op *spec.Op, i int) int {
	first := i
	for j := i - 1; j >= 0; j-- {
		sp, _ := s.opt.Editions.Get(j)
		if sp.Op(op.Method, op.Path) == nil {
			break
		}
		first = j
	}
	return first
}

// Node is a schema printed as a tree.
type Node struct {
	Name        string   `json:"name,omitempty"`
	Type        string   `json:"type"`
	Ref         string   `json:"ref,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Nullable    bool     `json:"nullable,omitempty"`
	ReadOnly    bool     `json:"read_only,omitempty"`
	WriteOnly   bool     `json:"write_only,omitempty"`
	Deprecated  bool     `json:"deprecated,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Rules       []string `json:"rules,omitempty"`
	Description string   `json:"description,omitempty"`
	// Again marks a reference already printed above; its children are
	// not repeated.
	Again    bool    `json:"again,omitempty"`
	Children []*Node `json:"children,omitempty"`
}

// MaxTree bounds the depth of printed schemas.
const MaxTree = 8

// Tree prints a schema. Recursive and repeated references stop at their
// second appearance on the same branch.
func Tree(name string, sc *spec.Schema) *Node {
	return tree(name, sc, map[*spec.Schema]bool{}, 0)
}

func tree(name string, sc *spec.Schema, path map[*spec.Schema]bool, depth int) *Node {
	if sc == nil {
		return &Node{Name: name, Type: "any"}
	}
	n := &Node{Name: name, Type: spec.Describe(sc), Ref: sc.Name}
	if path[sc] || depth > MaxTree {
		n.Again = true
		return n
	}
	path[sc] = true
	defer delete(path, sc)
	f := spec.Flatten(sc)
	n.Nullable, n.ReadOnly, n.WriteOnly, n.Deprecated, n.Description = f.Nullable, f.ReadOnly, f.WriteOnly, f.Deprecated, f.Description
	if f.Name == "" && sc.Name == "" {
		n.Type = spec.Describe(f)
	}
	for _, e := range f.Enum {
		n.Enum = append(n.Enum, fmt.Sprint(e))
	}
	n.Rules = rules(f)
	for _, p := range f.Props {
		c := tree(p.Name, p.Schema, path, depth+1)
		c.Required = f.IsRequired(p.Name)
		n.Children = append(n.Children, c)
	}
	if f.Items != nil {
		it := tree("[]", f.Items, path, depth+1)
		if f.Items.Name == "" && len(it.Children) > 0 {
			n.Children = append(n.Children, it.Children...)
		} else if f.Items.Name != "" {
			n.Children = append(n.Children, it)
		}
	}
	for i, alt := range append(append([]*spec.Schema{}, f.OneOf...), f.AnyOf...) {
		n.Children = append(n.Children, tree(fmt.Sprintf("option %d", i+1), alt, path, depth+1))
	}
	return n
}

func rules(s *spec.Schema) []string {
	var out []string
	num := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	if s.Min != nil {
		op := ">="
		if s.ExclMin {
			op = ">"
		}
		out = append(out, op+" "+num(*s.Min))
	}
	if s.Max != nil {
		op := "<="
		if s.ExclMax {
			op = "<"
		}
		out = append(out, op+" "+num(*s.Max))
	}
	if s.MinLen != nil {
		out = append(out, fmt.Sprintf("length >= %d", *s.MinLen))
	}
	if s.MaxLen != nil {
		out = append(out, fmt.Sprintf("length <= %d", *s.MaxLen))
	}
	if s.MinItems != nil {
		out = append(out, fmt.Sprintf("items >= %d", *s.MinItems))
	}
	if s.MaxItems != nil {
		out = append(out, fmt.Sprintf("items <= %d", *s.MaxItems))
	}
	if s.Pattern != "" {
		out = append(out, "matches "+s.Pattern)
	}
	if s.Default != nil {
		out = append(out, fmt.Sprintf("default %v", s.Default))
	}
	if s.NoExtra {
		out = append(out, "no other properties")
	}
	return out
}

// ParamView is a parameter as the panel prints it.
type ParamView struct {
	Name        string `json:"name"`
	In          string `json:"in"`
	Required    bool   `json:"required,omitempty"`
	Deprecated  bool   `json:"deprecated,omitempty"`
	Description string `json:"description,omitempty"`
	Schema      *Node  `json:"schema"`
	// Sample is a value that passes the schema, for filling in forms.
	Sample string `json:"sample,omitempty"`
}

// MediaView is one content type with a printed schema and a sample body.
type MediaView struct {
	Type   string `json:"type"`
	Schema *Node  `json:"schema"`
	Sample string `json:"sample,omitempty"`
	// Source says where the sample came from: example or generated.
	Source string `json:"source,omitempty"`
}

// ResponseView is one response.
type ResponseView struct {
	Code        string      `json:"code"`
	Description string      `json:"description,omitempty"`
	Content     []MediaView `json:"content,omitempty"`
	Headers     []ParamView `json:"headers,omitempty"`
}

// HistoryPoint is what happened to an operation in one edition.
type HistoryPoint struct {
	Index   int           `json:"index"`
	Version string        `json:"version"`
	Present bool          `json:"present"`
	Changes []diff.Change `json:"changes"`
}

func (s *Server) op(w http.ResponseWriter, r *http.Request) {
	sp, idx, err := s.edition(r)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	method, path := strings.ToUpper(r.URL.Query().Get("method")), r.URL.Query().Get("path")
	op := sp.Op(method, path)
	if op == nil {
		writeError(w, http.StatusNotFound, "no such operation in this edition")
		return
	}
	g := mock.NewGenerator(op.Title(), s.opt.Now())
	media := func(ms []*spec.Media) []MediaView {
		var out []MediaView
		for _, m := range ms {
			mv := MediaView{Type: m.Type, Schema: Tree("", m.Schema)}
			body, src := mock.Body(m, "", g)
			if b, err := json.MarshalIndent(body, "", "  "); err == nil {
				mv.Sample, mv.Source = string(b), src
			}
			out = append(out, mv)
		}
		return out
	}
	params := func(ps []*spec.Param) []ParamView {
		out := []ParamView{}
		for _, p := range ps {
			sample := ""
			if v := g.Value(p.Schema, p.Name); v != nil {
				sample = fmt.Sprint(v)
			}
			out = append(out, ParamView{p.Name, p.In, p.Required, p.Deprecated, p.Description, Tree("", p.Schema), sample})
		}
		return out
	}
	view := struct {
		Edition     int            `json:"edition"`
		Method      string         `json:"method"`
		Path        string         `json:"path"`
		ID          string         `json:"operation_id,omitempty"`
		Summary     string         `json:"summary,omitempty"`
		Description string         `json:"description,omitempty"`
		Tags        []string       `json:"tags,omitempty"`
		Deprecated  bool           `json:"deprecated,omitempty"`
		Params      []ParamView    `json:"parameters"`
		Body        *MediaBody     `json:"body,omitempty"`
		Responses   []ResponseView `json:"responses"`
		History     []HistoryPoint `json:"history"`
		Line        int            `json:"line"`
	}{Edition: idx, Method: op.Method, Path: op.Path, ID: op.ID, Summary: op.Summary, Description: op.Description,
		Tags: op.Tags, Deprecated: op.Deprecated, Params: params(op.Params), Line: op.Line}
	if op.Body != nil {
		view.Body = &MediaBody{Required: op.Body.Required, Description: op.Body.Description, Content: media(op.Body.Content)}
	}
	for _, rs := range op.Responses {
		rv := ResponseView{Code: rs.Code, Description: rs.Description, Content: media(rs.Content)}
		if len(rs.Headers) > 0 {
			rv.Headers = params(rs.Headers)
		}
		view.Responses = append(view.Responses, rv)
	}
	view.History = s.history(op.Method, op.Path)
	writeJSON(w, http.StatusOK, view)
}

// MediaBody is a request body.
type MediaBody struct {
	Required    bool        `json:"required,omitempty"`
	Description string      `json:"description,omitempty"`
	Content     []MediaView `json:"content"`
}

func (s *Server) history(method, path string) []HistoryPoint {
	list := s.opt.Editions.List()
	out := []HistoryPoint{}
	for i, ed := range list {
		hp := HistoryPoint{Index: i, Version: ed.Spec.Version, Present: ed.Spec.Op(method, path) != nil, Changes: []diff.Change{}}
		if i > 0 {
			_, groups := diff.Compare(list[i-1].Spec, ed.Spec).ByOp()
			for _, sp := range []*spec.Spec{ed.Spec, list[i-1].Spec} {
				if o := sp.Op(method, path); o != nil {
					if cs := groups[o.Title()]; len(cs) > 0 {
						hp.Changes = cs
						break
					}
				}
			}
		}
		out = append(out, hp)
	}
	return out
}

func (s *Server) check(w http.ResponseWriter, r *http.Request) {
	sp, idx, err := s.edition(r)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	probs := sp.Problems
	if probs == nil {
		probs = []*spec.Problem{}
	}
	writeJSON(w, http.StatusOK, struct {
		Edition  int             `json:"edition"`
		Source   string          `json:"source"`
		Problems []*spec.Problem `json:"problems"`
	}{idx, sp.Source, probs})
}

// WireStat counts the mock's answers for one operation.
type WireStat struct {
	Op      string `json:"operation"`
	Calls   int    `json:"calls"`
	Refused int    `json:"refused"`
	// Known is false for requests that matched no operation.
	Known bool `json:"known"`
}

func (s *Server) wire(w http.ResponseWriter, r *http.Request) {
	if s.opt.Mock == nil {
		writeJSON(w, http.StatusOK, map[string]any{"entries": []mock.Entry{}, "stats": []WireStat{}})
		return
	}
	n := 200
	if v, err := strconv.Atoi(r.URL.Query().Get("n")); err == nil && v > 0 && v <= 500 {
		n = v
	}
	entries := s.opt.Mock.Log(n)
	stats := map[string]*WireStat{}
	var order []string
	for _, e := range s.opt.Mock.Log(0) {
		key := e.Op
		if key == "" {
			key = e.Method + " " + e.Path
		}
		st := stats[key]
		if st == nil {
			st = &WireStat{Op: key, Known: e.Op != ""}
			stats[key] = st
			order = append(order, key)
		}
		st.Calls++
		if e.Status >= 400 {
			st.Refused++
		}
	}
	out := []WireStat{}
	for _, k := range order {
		out = append(out, *stats[k])
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": nonNil(entries), "stats": out})
}

func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	eds, stopEds := s.opt.Editions.Subscribe()
	defer stopEds()
	var wire <-chan mock.Entry
	if s.opt.Mock != nil {
		ch, stop := s.opt.Mock.Subscribe()
		defer stop()
		wire = ch
	}
	if err := sse(w, "hello", map[string]any{"editions": s.opt.Editions.Len()}); err != nil {
		return
	}
	fl.Flush()
	beat := time.NewTicker(s.opt.Heartbeat)
	defer beat.Stop()
	for {
		var err error
		select {
		case <-r.Context().Done():
			return
		case <-beat.C:
			_, err = fmt.Fprint(w, ": beat\n\n")
		case i, ok := <-eds:
			if !ok {
				return
			}
			err = sse(w, "edition", map[string]int{"index": i})
		case e, ok := <-wire:
			if !ok {
				return
			}
			err = sse(w, "wire", e)
		}
		if err != nil {
			return
		}
		fl.Flush()
	}
}

func sse(w http.ResponseWriter, event string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
	return err
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
