// Package demo carries three editions of an invented API and a client that
// keeps calling the mock, so the panel can be shown without real files.
package demo

import (
	"context"
	"embed"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/betulaydurmuss/specdrift/internal/spec"
)

//go:embed specs/*.yaml
var files embed.FS

// Versions are the editions in order.
var Versions = []string{"1.0", "1.1", "2.0"}

// Load returns the editions, oldest first.
func Load() ([]*spec.Spec, error) {
	var out []*spec.Spec
	for _, v := range Versions {
		name := "specs/pantry-" + v + ".yaml"
		b, err := files.ReadFile(name)
		if err != nil {
			return nil, err
		}
		s, err := spec.Parse(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		s.Source = strings.TrimPrefix(name, "specs/")
		out = append(out, s)
	}
	return out, nil
}

// File returns one embedded description, for examples and tests.
func File(version string) ([]byte, error) {
	return files.ReadFile("specs/pantry-" + version + ".yaml")
}

type call struct {
	method, path, body string
	header             map[string]string
	weight             int
}

// Calls a front-end might make against version 2.0, with a few mistakes.
var calls = []call{
	{"GET", "/items?limit=20", "", nil, 14},
	{"GET", "/items?category=dairy&expiring_within=3", "", nil, 8},
	{"GET", "/items/0d6f4b1c-2a7e-4f3b-9a51-6c8d2e7f1a90", "", nil, 9},
	{"GET", "/items/0d6f4b1c-2a7e-4f3b-9a51-6c8d2e7f1a90/history", "", nil, 3},
	{"PATCH", "/items/0d6f4b1c-2a7e-4f3b-9a51-6c8d2e7f1a90", `{"quantity": 4}`, map[string]string{"Content-Type": "application/json"}, 5},
	{"POST", "/items", `{"name": "Yoghurt", "quantity": 2, "category": "dairy", "expires": "2026-12-20"}`, map[string]string{"Content-Type": "application/json", "X-Household": "h-2041"}, 6},
	{"POST", "/items/bulk", `[{"name": "Flour", "quantity": 1, "category": "pantry"}, {"name": "Leeks", "quantity": 3, "category": "produce"}]`, map[string]string{"Content-Type": "application/json", "X-Household": "h-2041"}, 2},
	{"GET", "/recipes?only_cookable=true", "", nil, 7},
	{"GET", "/recipes/shakshuka", "", nil, 5},
	{"POST", "/recipes/shakshuka/cook", `{"servings": 2}`, map[string]string{"Content-Type": "application/json"}, 3},
	{"GET", "/health", "", nil, 4},
	// A client still on 1.x.
	{"GET", "/shopping-list", "", nil, 3},
	{"DELETE", "/items/0d6f4b1c-2a7e-4f3b-9a51-6c8d2e7f1a90", "", nil, 2},
	{"POST", "/items", `{"name": "Milk", "quantity": 1, "unit": "l"}`, map[string]string{"Content-Type": "application/json"}, 3},
	{"GET", "/items?limit=150", "", nil, 2},
	{"POST", "/recipes/shakshuka/cook", ``, nil, 2},
	{"GET", "/items/42", "", nil, 1},
}

// Traffic calls h at irregular intervals around every until ctx ends.
func Traffic(ctx context.Context, h http.Handler, every time.Duration, seed uint64) {
	rng := rand.New(rand.NewPCG(seed, seed^0xa5a5)) //nolint:gosec // invented traffic
	total := 0
	for _, c := range calls {
		total += c.weight
	}
	for {
		wait := every/2 + time.Duration(rng.Int64N(int64(every)))
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		n := rng.IntN(total)
		var c call
		for _, x := range calls {
			if n < x.weight {
				c = x
				break
			}
			n -= x.weight
		}
		Send(h, c.method, c.path, c.body, c.header)
	}
}

// Send makes one request against h without a network.
func Send(h http.Handler, method, path, body string, header map[string]string) int {
	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	req.Header.Set("User-Agent", "pantry-web/3.4")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w.Code
}

// Warm sends n calls at once so the wire is not empty when the panel opens.
func Warm(h http.Handler, n int, seed uint64) {
	rng := rand.New(rand.NewPCG(seed, seed+7)) //nolint:gosec // invented traffic
	for range n {
		c := calls[rng.IntN(len(calls))]
		Send(h, c.method, c.path, c.body, c.header)
	}
}
