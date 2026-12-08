package server

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/betulaydurmuss/specdrift/internal/demo"
	"github.com/betulaydurmuss/specdrift/internal/mock"
	"github.com/betulaydurmuss/specdrift/internal/spec"
)

func setup(t *testing.T, token string) (*httptest.Server, *mock.Mock) {
	t.Helper()
	eds, err := demo.Load()
	if err != nil {
		t.Fatal(err)
	}
	m := mock.New(eds[2], mock.Options{Validate: true})
	ts := httptest.NewServer(New(Options{Editions: Fixed(eds), Mock: m, Token: token, Heartbeat: 50 * time.Millisecond}))
	t.Cleanup(ts.Close)
	return ts, m
}

func get(t *testing.T, url string, v any) int {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if v != nil && res.StatusCode == http.StatusOK {
		if err := json.NewDecoder(res.Body).Decode(v); err != nil {
			t.Fatal(err)
		}
	}
	return res.StatusCode
}

func TestEditionsAndCompare(t *testing.T) {
	ts, _ := setup(t, "")
	var eds []EditionView
	get(t, ts.URL+"/api/editions", &eds)
	if len(eds) != 3 || eds[2].Version != "2.0" || eds[0].Operations != 10 {
		t.Fatalf("%+v", eds)
	}
	var cmp struct {
		From, To int
		Report   struct {
			Changes []struct{ Level, Code string }
		}
		Front struct{ Kicker, Headline string }
	}
	get(t, ts.URL+"/api/compare", &cmp)
	if cmp.From != 1 || cmp.To != 2 || cmp.Front.Kicker != "Breaking" || len(cmp.Report.Changes) == 0 {
		t.Fatalf("%+v", cmp.Front)
	}
	get(t, ts.URL+"/api/compare?to=1", &cmp)
	if cmp.From != 0 || cmp.Front.Kicker == "Breaking" {
		t.Fatalf("%+v", cmp)
	}
	if code := get(t, ts.URL+"/api/compare?from=7", nil); code != http.StatusBadRequest {
		t.Fatal(code)
	}
	var surface []SurfacePoint
	get(t, ts.URL+"/api/surface", &surface)
	if len(surface) != 3 || surface[0].Added != 10 || surface[2].Removed != 2 || surface[2].Added != 1 || surface[2].Breaking == 0 {
		t.Fatalf("%+v", surface)
	}
	if s := surface[2]; s.Same+s.Changed+s.Added != eds[2].Operations {
		t.Fatalf("surface does not add up: %+v", s)
	}
}

func TestOps(t *testing.T) {
	ts, _ := setup(t, "")
	var ops []OpBrief
	get(t, ts.URL+"/api/ops", &ops)
	byTitle := map[string]OpBrief{}
	for _, o := range ops {
		byTitle[o.Method+" "+o.Path] = o
	}
	if o := byTitle["POST /items/bulk"]; o.Since != 2 || o.Level != "info" {
		t.Fatalf("%+v", o)
	}
	if o := byTitle["GET /items/{itemId}/history"]; o.Since != 1 {
		t.Fatalf("%+v", o)
	}
	if o := byTitle["GET /health"]; o.Since != 0 || o.Level != "warning" {
		t.Fatalf("%+v", o)
	}
	var op struct {
		Params    []ParamView `json:"parameters"`
		Body      *MediaBody
		Responses []ResponseView
		History   []HistoryPoint
	}
	get(t, ts.URL+"/api/op?method=post&path=/items", &op)
	if len(op.Params) != 1 || op.Params[0].Name != "X-Household" || op.Body == nil || op.Body.Content[0].Schema.Ref != "NewItem" {
		t.Fatalf("%+v", op)
	}
	if !strings.Contains(op.Responses[0].Content[0].Sample, `"name": "Eggs"`) {
		t.Fatalf("sample %s", op.Responses[0].Content[0].Sample)
	}
	if len(op.History) != 3 || !op.History[0].Present || len(op.History[2].Changes) == 0 {
		t.Fatalf("history %+v", op.History)
	}
	get(t, ts.URL+"/api/op?method=get&path=/shopping-list&edition=0", &op)
	if len(op.History) != 3 || op.History[2].Present || op.History[2].Changes[0].Code != "endpoint-removed" {
		t.Fatalf("removed op history %+v", op.History)
	}
	if code := get(t, ts.URL+"/api/op?method=get&path=/nope", nil); code != http.StatusNotFound {
		t.Fatal(code)
	}
	var check struct{ Problems []spec.Problem }
	if code := get(t, ts.URL+"/api/check?edition=0", &check); code != http.StatusOK {
		t.Fatal(code)
	}
}

func TestTree(t *testing.T) {
	eds, _ := demo.Load()
	n := Tree("", eds[2].Schema("Item"))
	if n.Ref != "Item" || len(n.Children) < 5 {
		t.Fatalf("%+v", n)
	}
	var name, barcode *Node
	for _, c := range n.Children {
		switch c.Name {
		case "name":
			name = c
		case "barcode":
			barcode = c
		}
	}
	if !name.Required || name.Rules[0] != "length >= 1" || !barcode.Nullable {
		t.Fatalf("name %+v barcode %+v", name, barcode)
	}
	s, err := spec.Parse([]byte("openapi: 3.0.0\ninfo: {title: t, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n    N:\n      type: object\n      properties:\n        next: {$ref: '#/components/schemas/N'}\n"))
	if err != nil {
		t.Fatal(err)
	}
	rec := Tree("", s.Schema("N"))
	if !rec.Children[0].Again {
		t.Fatalf("recursion %+v", rec.Children[0])
	}
}

func TestMockAndWire(t *testing.T) {
	ts, _ := setup(t, "")
	res, err := http.Get(ts.URL + "/mock/items?limit=3")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("X-Mock") != "specdrift" || res.Header.Get("Content-Security-Policy") != "" {
		t.Fatalf("%d %v", res.StatusCode, res.Header)
	}
	http.Get(ts.URL + "/mock/items?limit=900")
	var wire struct {
		Entries []mock.Entry
		Stats   []WireStat
	}
	get(t, ts.URL+"/api/wire", &wire)
	if len(wire.Entries) != 2 || wire.Entries[0].Status != 400 || wire.Stats[0].Calls != 2 || wire.Stats[0].Refused != 1 {
		t.Fatalf("%+v", wire)
	}
}

func TestToken(t *testing.T) {
	ts, _ := setup(t, "s3cret")
	for _, p := range []string{"/api/editions", "/mock/health"} {
		if code := get(t, ts.URL+p, nil); code != http.StatusUnauthorized {
			t.Errorf("%s: %d", p, code)
		}
		if code := get(t, ts.URL+p+"?token=s3cret", nil); code != http.StatusOK {
			t.Errorf("%s with token: %d", p, code)
		}
	}
	if code := get(t, ts.URL+"/healthz", nil); code != http.StatusOK {
		t.Fatal("health")
	}
	res, _ := http.Get(ts.URL + "/")
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatal("ui")
	}
}

func TestStreamAndReload(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for _, v := range []string{"1.0", "2.0"} {
		b, _ := demo.File(v)
		p := filepath.Join(dir, v+".yaml")
		os.WriteFile(p, b, 0o600)
		paths = append(paths, p)
	}
	eds, err := Open(paths)
	if err != nil {
		t.Fatal(err)
	}
	var swapped *spec.Spec
	eds.OnChange = func(s *spec.Spec) { swapped = s }
	m := mock.New(eds.list[1].Spec, mock.Options{})
	ts := httptest.NewServer(New(Options{Editions: eds, Mock: m, Heartbeat: 50 * time.Millisecond}))
	defer ts.Close()

	res, err := http.Get(ts.URL + "/api/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	want := []string{"event: hello", "event: wire", "event: edition"}
	deadline := time.After(10 * time.Second)
	for i := 0; i < len(want); {
		select {
		case l := <-lines:
			if l != want[i] {
				continue
			}
			switch i {
			case 0:
				http.Get(ts.URL + "/mock/health")
			case 1:
				b, _ := demo.File("1.1")
				os.WriteFile(paths[1], b, 0o600)
				future := time.Now().Add(time.Hour)
				os.Chtimes(paths[1], future, future)
				eds.reload(nil)
			}
			i++
		case <-deadline:
			t.Fatalf("waiting for %q", want[i])
		}
	}
	if swapped == nil || swapped.Version != "1.1" {
		t.Fatal("reload should hand the newest edition to the mock")
	}
	os.WriteFile(paths[1], []byte("openapi: 3.0.0\ninfo: ["), 0o600)
	later := time.Now().Add(2 * time.Hour)
	os.Chtimes(paths[1], later, later)
	var failed string
	eds.reload(func(_ string, err error) { failed = err.Error() })
	if failed == "" || eds.List()[1].Err == "" || eds.List()[1].Spec.Version != "1.1" {
		t.Fatal("a broken file keeps the last good version")
	}
}
