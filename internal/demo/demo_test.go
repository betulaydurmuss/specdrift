package demo

import (
	"context"
	"testing"
	"time"

	"github.com/betulaydurmuss/specdrift/internal/mock"
	"github.com/betulaydurmuss/specdrift/internal/spec"
)

func TestEditions(t *testing.T) {
	eds, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(eds) != 3 || eds[2].Version != "2.0" || eds[0].Source != "pantry-1.0.yaml" {
		t.Fatalf("%d editions", len(eds))
	}
	for _, s := range eds[:2] {
		if n := s.Count(spec.Error) + s.Count(spec.Warning); n != 0 {
			t.Errorf("%s has %d problems: %+v", s.Version, n, s.Problems[0])
		}
	}
	// 2.0 is a draft with something for the corrections page.
	if last := eds[2]; last.Count(spec.Error) != 0 || last.Count(spec.Warning) != 1 || last.Count(spec.Info) != 1 {
		t.Errorf("2.0 problems: %+v", last.Problems)
	}
	if _, err := File("9.9"); err == nil {
		t.Fatal("missing file")
	}
}

func TestTraffic(t *testing.T) {
	eds, _ := Load()
	m := mock.New(eds[2], mock.Options{Validate: true})
	codes := map[int]int{}
	for _, c := range calls {
		codes[Send(m, c.method, c.path, c.body, c.header)]++
	}
	if codes[200] == 0 || codes[201] == 0 || codes[400] == 0 || codes[404] == 0 || codes[405] == 0 {
		t.Fatalf("the demo should show every kind of answer: %v", codes)
	}
	Warm(m, 10, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	Traffic(ctx, m, 20*time.Millisecond, 2)
	if len(m.Log(0)) < len(calls)+10+2 {
		t.Fatalf("only %d entries", len(m.Log(0)))
	}
}
