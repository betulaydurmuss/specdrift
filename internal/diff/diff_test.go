package diff

import (
	"strings"
	"testing"

	"github.com/betulaydurmuss/specdrift/internal/spec"
)

func load(t *testing.T, version string) *spec.Spec {
	t.Helper()
	s, err := spec.Load("../demo/specs/pantry-" + version + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// found reports whether a change with this level, code, operation and
// location prefix is in the report.
func found(r *Report, level, code, op, where string) bool {
	for _, c := range r.Changes {
		if c.Level == level && c.Code == code && c.Op == op && strings.HasPrefix(c.Where, where) {
			return true
		}
	}
	return false
}

func TestAdditiveRelease(t *testing.T) {
	r := Compare(load(t, "1.0"), load(t, "1.1"))
	if n := r.Count(Breaking); n != 0 {
		t.Fatalf("1.1 should not break anything, found %d: %+v", n, r.Changes[0])
	}
	checks := []struct{ level, code, op, where string }{
		{Info, "param-added", "GET /items", "query parameter expiring_within"},
		{Info, "endpoint-added", "GET /items/{itemId}/history", ""},
		{Warning, "endpoint-deprecated", "DELETE /items/{itemId}", ""},
		{Warning, "enum-value-added", "GET /items/{itemId}", "response 200: category"},
		{Info, "enum-value-added", "POST /items", "request body: category"},
		{Info, "property-added", "GET /items", "response 200: [].location"},
		{Info, "response-added", "POST /recipes/{recipeId}/cook", "response 429"},
		{Info, "version-changed", "", "info.version"},
	}
	for _, c := range checks {
		if !found(r, c.level, c.code, c.op, c.where) {
			t.Errorf("missing %+v", c)
		}
	}
	if r.Old.Version != "1.0" || r.New.Ops != r.Old.Ops+1 || r.Touched != 7 {
		t.Errorf("sides %+v %+v touched %d", r.Old, r.New, r.Touched)
	}
}

func TestBreakingRelease(t *testing.T) {
	r := Compare(load(t, "1.1"), load(t, "2.0"))
	checks := []struct{ level, code, op, where string }{
		{Breaking, "endpoint-removed", "GET /shopping-list", ""},
		{Warning, "endpoint-removed", "DELETE /items/{itemId}", ""},
		{Breaking, "maximum-lowered", "GET /items", "query parameter limit"},
		{Breaking, "param-required-added", "POST /items", "header parameter X-Household"},
		{Breaking, "property-now-required", "POST /items", "request body: category"},
		{Warning, "property-removed", "POST /items", "request body: unit"},
		{Breaking, "property-removed", "GET /items/{itemId}", "response 200: unit"},
		{Breaking, "now-nullable", "GET /items", "response 200: [].barcode"},
		{Info, "nullable-changed", "POST /items", "request body: barcode"},
		{Breaking, "body-now-required", "POST /recipes/{recipeId}/cook", "request body"},
		{Breaking, "property-now-required", "POST /recipes/{recipeId}/cook", "request body: servings"},
		{Breaking, "type-changed", "GET /recipes/{recipeId}", "response 200: minutes"},
		{Warning, "operation-id-changed", "GET /recipes/{recipeId}", "operationId"},
		{Warning, "enum-value-added", "GET /health", "response 200: status"},
		{Warning, "server-removed", "", "servers"},
		{Info, "endpoint-added", "POST /items/bulk", ""},
		{Info, "required-changed", "GET /items/{itemId}", "response 200: category"},
	}
	for _, c := range checks {
		if !found(r, c.level, c.code, c.op, c.where) {
			t.Errorf("missing %+v", c)
		}
	}
	// Levels come out most serious first.
	for i := 1; i < len(r.Changes); i++ {
		if level(r.Changes[i].Level) < level(r.Changes[i-1].Level) {
			t.Fatalf("change %d out of order", i)
		}
	}
	order, groups := r.ByOp()
	if len(order) == 0 || len(groups["GET /shopping-list"]) != 1 {
		t.Fatalf("groups %v", order)
	}
}

func level(l string) int { return map[string]int{Breaking: 0, Warning: 1, Info: 2}[l] }

func TestIdentical(t *testing.T) {
	a := load(t, "2.0")
	r := Compare(a, a)
	if len(r.Changes) != 0 || r.Touched != 0 {
		t.Fatalf("%+v", r.Changes)
	}
}

func parse(t *testing.T, src string) *spec.Spec {
	t.Helper()
	s, err := spec.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const base = `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /a/{id}:
    post:
      operationId: a
      parameters:
        - {name: id, in: path, required: true, schema: {type: integer}}
      requestBody:
        content:
          application/json:
            schema: %s
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema: %s
`

func pair(t *testing.T, reqA, respA, reqB, respB string) *Report {
	t.Helper()
	return Compare(parse(t, strings.Replace(strings.Replace(base, "%s", reqA, 1), "%s", respA, 1)),
		parse(t, strings.Replace(strings.Replace(base, "%s", reqB, 1), "%s", respB, 1)))
}

func TestDirections(t *testing.T) {
	obj := `{type: object, properties: {n: {type: integer}}}`
	cases := []struct {
		name                  string
		reqA, respA, reqB, rB string
		level, code           string
	}{
		{"widen request number", `{type: integer}`, obj, `{type: number}`, obj, Info, "type-changed"},
		{"widen response number", obj, `{type: integer}`, obj, `{type: number}`, Breaking, "type-changed"},
		{"request enum shrinks", `{type: string, enum: [a, b]}`, obj, `{type: string, enum: [a]}`, obj, Breaking, "enum-value-removed"},
		{"response enum shrinks", obj, `{type: string, enum: [a, b]}`, obj, `{type: string, enum: [a]}`, Info, "enum-value-removed"},
		{"request gains enum", `{type: string}`, obj, `{type: string, enum: [a]}`, obj, Breaking, "enum-added"},
		{"request min length", `{type: string, minLength: 1}`, obj, `{type: string, minLength: 3}`, obj, Breaking, "min-length-raised"},
		{"response max relaxed", obj, `{type: integer, maximum: 5}`, obj, `{type: integer, maximum: 9}`, Info, "maximum-raised"},
		{"request pattern", `{type: string}`, obj, `{type: string, pattern: "^a"}`, obj, Breaking, "pattern-changed"},
		{"closed request object", obj, obj, `{type: object, additionalProperties: false, properties: {n: {type: integer}}}`, obj, Breaking, "extra-properties-refused"},
		{"request no longer nullable", `{type: string, nullable: true}`, obj, `{type: string}`, obj, Breaking, "no-longer-nullable"},
		{"response optional", obj, `{type: object, required: [n], properties: {n: {type: integer}}}`, obj, obj, Breaking, "property-now-optional"},
		{"response variants grow", obj, `{oneOf: [{type: string}]}`, obj, `{oneOf: [{type: string}, {type: integer}]}`, Breaking, "variants-changed"},
		{"array items", `{type: array, items: {type: string}}`, obj, `{type: array, items: {type: integer}}`, obj, Breaking, "type-changed"},
		{"format", `{type: string}`, obj, `{type: string, format: email}`, obj, Warning, "format-changed"},
	}
	for _, c := range cases {
		r := pair(t, c.reqA, c.respA, c.reqB, c.rB)
		found := false
		for _, ch := range r.Changes {
			if ch.Level == c.level && ch.Code == c.code {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: want %s %s, got %+v", c.name, c.level, c.code, r.Changes)
		}
	}
}

func TestReadOnlyIgnoredInRequests(t *testing.T) {
	a := `{type: object, properties: {id: {type: string, readOnly: true}}}`
	b := `{type: object, required: [id], properties: {id: {type: integer, readOnly: true}}}`
	r := pair(t, a, `{type: object}`, b, `{type: object}`)
	if len(r.Changes) != 0 {
		t.Fatalf("read-only properties do not concern requests: %+v", r.Changes)
	}
}

func TestRecursiveSchemas(t *testing.T) {
	src := `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /n:
    get:
      operationId: n
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema: {$ref: "#/components/schemas/Node"}
components:
  schemas:
    Node:
      type: object
      properties:
        name: {type: %s}
        children: {type: array, items: {$ref: "#/components/schemas/Node"}}
`
	r := Compare(parse(t, strings.Replace(src, "%s", "string", 1)), parse(t, strings.Replace(src, "%s", "integer", 1)))
	if r.Count(Breaking) != 1 {
		t.Fatalf("%+v", r.Changes)
	}
}

func TestPathParamsMatchedByPosition(t *testing.T) {
	a := parse(t, strings.Replace(base, "%s", "{type: object}", 2))
	b := parse(t, strings.ReplaceAll(strings.Replace(base, "%s", "{type: object}", 2), "{id}", "{key}"))
	b.Ops[0].Params[0].Name = "key"
	r := Compare(a, b)
	if len(r.Changes) != 1 || r.Changes[0].Code != "path-param-renamed" {
		t.Fatalf("%+v", r.Changes)
	}
}
