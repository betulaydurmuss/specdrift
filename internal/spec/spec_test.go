package spec

import (
	"strings"
	"testing"
)

func load(t *testing.T) *Spec {
	t.Helper()
	s, err := Load("testdata/shop.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestModel(t *testing.T) {
	s := load(t)
	if s.Title != "Shop" || s.Version != "1.0" || s.Source != "shop.yaml" || s.Servers[0] != "https://shop.example/api" {
		t.Fatalf("%+v", s)
	}
	var titles []string
	for _, op := range s.Ops {
		titles = append(titles, op.Title())
	}
	if got := strings.Join(titles, ","); got != "GET /broken/{a},GET /items,POST /items,GET /items/{id},DELETE /items/{id}" {
		t.Fatal(got)
	}
	list := s.Op("get", "/items")
	if len(list.Params) != 1 || list.Params[0].Name != "limit" || *list.Params[0].Schema.Max != 100 {
		t.Fatalf("parameter reference: %+v", list.Params)
	}
	r := list.Responses[0]
	if r.Code != "200" || r.Headers[0].Name != "X-Total" || r.Content[0].Schema.Items.Name != "Item" {
		t.Fatalf("response %+v", r)
	}
	if s.Op("GET", "/items/{itemId}") == nil {
		t.Fatal("lookup should ignore parameter names")
	}
	get := s.Op("GET", "/items/{id}")
	if len(get.Params) != 1 || get.Params[0].Schema.Format != "uuid" {
		t.Fatal("path-level parameters are inherited")
	}
	post := s.Op("POST", "/items")
	if !post.Body.Required || post.Body.Content[0].Schema.Name != "NewItem" || post.Responses[0].Description != "Created" {
		t.Fatalf("body %+v", post.Body)
	}
}

func TestSchemas(t *testing.T) {
	s := load(t)
	item := s.Schema("Item")
	flat := Flatten(item)
	if flat.Prop("name") == nil || flat.Prop("id") == nil || !flat.IsRequired("name") || !flat.IsRequired("id") {
		t.Fatalf("flatten: %+v", flat)
	}
	if flat.Prop("parent") != item {
		t.Fatal("recursive reference should point back at the component")
	}
	status := flat.Prop("status")
	if !status.Nullable || len(status.Enum) != 2 || Describe(status) != "string?" {
		t.Fatalf("status %+v %s", status, Describe(status))
	}
	price := s.Schema("NewItem").Prop("price")
	if !price.ExclMin || *price.Min != 0 {
		t.Fatal("exclusive minimum")
	}
	if got := Describe(s.Schema("NewItem").Prop("tags")); got != "array of string" {
		t.Fatal(got)
	}
	if got := Describe(flat.Prop("id")); got != "string(uuid)" {
		t.Fatal(got)
	}
}

func TestProblems(t *testing.T) {
	s := load(t)
	want := []string{
		`operationId "getItem" is also used by GET /broken/{a}`,
		"path parameter {a} is not described",
		`path parameter "b" is not in the path`,
		`path parameter "b" must be required`,
		"no success response",
		"DELETE /items/{id}: no operationId",
		"array without items",
		"Orphan: schema is never used",
	}
	var got []string
	for _, p := range s.Problems {
		got = append(got, p.Severity+" "+p.Where+": "+p.Message)
	}
	all := strings.Join(got, "\n")
	for _, w := range want {
		if !strings.Contains(all, w) {
			t.Errorf("missing %q in\n%s", w, all)
		}
	}
	if s.Count(Error) != 4 || s.Problems[0].Severity != Error {
		t.Errorf("%d errors, first %s\n%s", s.Count(Error), s.Problems[0].Severity, all)
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string]string{
		"swagger: '2.0'\n":           "swagger 2.0",
		"openapi: 2.5\n":             "want 3.x",
		"- a\n":                      "not an OpenAPI document",
		"openapi: 3.1.0\npaths: {\n": "flow",
	}
	for src, want := range cases {
		_, err := Parse([]byte(src))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", src, err)
		}
	}
}

func TestOpenAPI31(t *testing.T) {
	s, err := Parse([]byte(`{"openapi": "3.1.0", "info": {"title": "x", "version": "1"},
	  "paths": {"/a": {"get": {"operationId": "a", "responses": {"200": {"description": "ok",
	    "content": {"application/json": {"schema": {"type": ["integer", "null"], "exclusiveMaximum": 10}}}}}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	sc := s.Ops[0].Responses[0].Content[0].Schema
	if sc.Type != "integer" || !sc.Nullable || !sc.ExclMax || *sc.Max != 10 {
		t.Fatalf("%+v", sc)
	}
	if len(s.Problems) != 0 {
		t.Fatalf("%+v", s.Problems[0])
	}
}

func TestTemplate(t *testing.T) {
	if Template("/a/{x}/b/{y}") != "/a/{}/b/{}" || strings.Join(PathParams("/a/{x}/b/{y}"), ",") != "x,y" {
		t.Fatal("template")
	}
}
