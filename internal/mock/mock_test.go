package mock

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/betulaydurmuss/specdrift/internal/spec"
)

var now = time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)

func pantry(t *testing.T, v string) *spec.Spec {
	t.Helper()
	s, err := spec.Load("../demo/specs/pantry-" + v + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func do(t *testing.T, h http.Handler, method, target, body string, hdr map[string]string) (*http.Response, string) {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, r)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	res := w.Result()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func TestResponses(t *testing.T) {
	m := New(pantry(t, "2.0"), Options{Validate: true, Now: func() time.Time { return now }})
	res, body := do(t, m, "GET", "/items?limit=5", "", nil)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/json" || res.Header.Get("X-Total-Count") == "" {
		t.Fatalf("%d %v %s", res.StatusCode, res.Header, body)
	}
	var items []map[string]any
	if err := json.Unmarshal([]byte(body), &items); err != nil || len(items) < 2 {
		t.Fatalf("%v %s", err, body)
	}
	if items[0]["name"] != "Eggs" {
		t.Fatalf("schema examples should be used: %v", items[0])
	}
	if problems := Validate(anyOf(body), m.Spec().Op("GET", "/items").Responses[0].Content[0].Schema, false, ""); len(problems) != 0 {
		t.Fatalf("generated response does not match its own schema: %v", problems)
	}
	// The server's base path is accepted too, and answers are stable.
	_, again := do(t, m, "GET", "/v2/items?limit=5", "", nil)
	_, same := do(t, m, "GET", "/items?limit=5", "", nil)
	if again == "" || same != body {
		t.Fatal("same request should get the same answer")
	}
	res, _ = do(t, m, "GET", "/items/7d3b1f0e-8a8c-4e57-9a0e-5b6f7c8d9e0f", "", map[string]string{"Prefer": "code=404"})
	if res.StatusCode != 404 {
		t.Fatalf("prefer code: %d", res.StatusCode)
	}
	res, _ = do(t, m, "HEAD", "/health", "", nil)
	if res.StatusCode != 405 {
		t.Fatalf("head without a description: %d", res.StatusCode)
	}
}

func anyOf(s string) any {
	var v any
	_ = json.Unmarshal([]byte(s), &v)
	return v
}

func TestRouting(t *testing.T) {
	m := New(pantry(t, "2.0"), Options{Validate: true})
	res, body := do(t, m, "POST", "/items/bulk", `[{"name": "Milk", "quantity": 1, "category": "dairy"}]`, map[string]string{"X-Household": "h-1", "Content-Type": "application/json"})
	if res.StatusCode != 201 {
		t.Fatalf("literal segments win over parameters: %d %s", res.StatusCode, body)
	}
	if res, _ := do(t, m, "GET", "/nowhere", "", nil); res.StatusCode != 404 {
		t.Fatal(res.StatusCode)
	}
	res, _ = do(t, m, "DELETE", "/items/7d3b1f0e-8a8c-4e57-9a0e-5b6f7c8d9e0f", "", nil)
	if res.StatusCode != 405 || !strings.Contains(res.Header.Get("Allow"), "PATCH") {
		t.Fatalf("%d %s", res.StatusCode, res.Header.Get("Allow"))
	}
	res, _ = do(t, m, "OPTIONS", "/items", "", map[string]string{"Access-Control-Request-Method": "POST", "Origin": "http://localhost:3000"})
	if res.StatusCode != 204 || res.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatal("preflight")
	}
}

func TestValidation(t *testing.T) {
	m := New(pantry(t, "2.0"), Options{Validate: true})
	cases := []struct {
		method, target, body string
		hdr                  map[string]string
		want                 string
	}{
		{"GET", "/items?limit=500", "", nil, "query limit: 500 is above the maximum 100"},
		{"GET", "/items?limit=many", "", nil, `query limit: "many" is not a number`},
		{"GET", "/items?category=sweets", "", nil, `"sweets" is not one of`},
		{"GET", "/items/not-a-uuid", "", nil, "is not a UUID"},
		{"POST", "/items", `{"name": "Milk", "quantity": 1, "category": "dairy"}`, map[string]string{"Content-Type": "application/json"}, "header X-Household: required parameter is missing"},
		{"POST", "/items", `{"name": "", "quantity": -1}`, map[string]string{"Content-Type": "application/json", "X-Household": "h"}, "body.category: required property is missing"},
		{"POST", "/items", `{"name": "", "quantity": -1, "category": "dairy"}`, map[string]string{"Content-Type": "application/json", "X-Household": "h"}, "body.quantity: -1 is below the minimum 0"},
		{"POST", "/items", `{"name": 3, "quantity": 1, "category": "dairy"}`, map[string]string{"Content-Type": "application/json", "X-Household": "h"}, "body.name: want a string"},
		{"POST", "/items", `{oops`, map[string]string{"Content-Type": "application/json", "X-Household": "h"}, "not valid JSON"},
		{"POST", "/items", `name=x`, map[string]string{"Content-Type": "application/x-www-form-urlencoded", "X-Household": "h"}, "is not one of application/json"},
		{"POST", "/recipes/shakshuka/cook", "", nil, "a request body is required"},
		{"POST", "/recipes/Bad_Id/cook", `{"servings": 2}`, map[string]string{"Content-Type": "application/json"}, "does not match"},
	}
	for _, c := range cases {
		res, body := do(t, m, c.method, c.target, c.body, c.hdr)
		body = strings.ReplaceAll(body, `\"`, `"`)
		if res.StatusCode != 400 || !strings.Contains(body, c.want) {
			t.Errorf("%s %s: %d %s\nwant %q", c.method, c.target, res.StatusCode, body, c.want)
		}
	}
	m2 := New(pantry(t, "2.0"), Options{})
	if res, _ := do(t, m2, "GET", "/items?limit=500", "", nil); res.StatusCode != 200 {
		t.Fatal("validation off should answer anyway")
	}
}

func TestLog(t *testing.T) {
	m := New(pantry(t, "1.0"), Options{Validate: true, Keep: 3})
	ch, cancel := m.Subscribe()
	defer cancel()
	for _, p := range []string{"/health", "/items", "/nowhere", "/items?limit=0"} {
		do(t, m, "GET", p, "", nil)
	}
	log := m.Log(0)
	if len(log) != 3 || log[0].Status != 400 || log[0].Source != "validation" || log[1].Source != "routing" || log[2].Op != "GET /items" {
		t.Fatalf("%+v", log)
	}
	if e := <-ch; e.Path != "/health" || e.Source != "generated" || e.ID != 1 {
		t.Fatalf("%+v", e)
	}
	m.Swap(pantry(t, "2.0"))
	if res, _ := do(t, m, "GET", "/shopping-list", "", nil); res.StatusCode != 404 {
		t.Fatal("swap should drop removed routes")
	}
}

func TestGenerator(t *testing.T) {
	s := pantry(t, "2.0")
	g := NewGenerator("x", now)
	item := g.Value(s.Schema("Item"), "").(map[string]any)
	if problems := Validate(item, s.Schema("Item"), false, ""); len(problems) != 0 {
		t.Fatalf("%v %v", item, problems)
	}
	str := func(src string) string {
		ss, err := spec.Parse([]byte("openapi: 3.0.0\ninfo: {title: t, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n    S: " + src + "\n"))
		if err != nil {
			t.Fatal(err)
		}
		v, _ := NewGenerator(src, now).Value(ss.Schema("S"), "").(string)
		return v
	}
	if v := str(`{type: string, pattern: "^[A-Z]{3}-[0-9]{4}$"}`); len(v) != 8 || v[3] != '-' {
		t.Fatalf("pattern %q", v)
	}
	if v := str(`{type: string, format: uuid}`); !uuidRe.MatchString(v) {
		t.Fatalf("uuid %q", v)
	}
	if v := str(`{type: string, format: date-time}`); checkFormat("date-time", v) != "" {
		t.Fatalf("date-time %q", v)
	}
	if v := str(`{type: string, minLength: 30}`); len(v) < 30 {
		t.Fatalf("min length %q", v)
	}
}

func TestRecursiveGeneration(t *testing.T) {
	s, err := spec.Parse([]byte(`openapi: 3.0.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Node:
      type: object
      required: [name]
      properties:
        name: {type: string}
        children: {type: array, items: {$ref: "#/components/schemas/Node"}}
`))
	if err != nil {
		t.Fatal(err)
	}
	v := NewGenerator("n", now).Value(s.Schema("Node"), "")
	b, _ := json.Marshal(v)
	if len(b) > 2000 {
		t.Fatalf("recursion was not bounded: %d bytes", len(b))
	}
}
