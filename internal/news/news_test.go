package news

import (
	"strings"
	"testing"

	"github.com/betulaydurmuss/specdrift/internal/diff"
	"github.com/betulaydurmuss/specdrift/internal/spec"
)

func compare(t *testing.T, a, b string) *diff.Report {
	t.Helper()
	sa, err := spec.Load("../demo/specs/pantry-" + a + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	sb, err := spec.Load("../demo/specs/pantry-" + b + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	return diff.Compare(sa, sb)
}

func TestBreakingFront(t *testing.T) {
	f := Write(compare(t, "1.1", "2.0"))
	if f.Kicker != "Breaking" || !strings.HasPrefix(f.Headline, "/shopping-list withdrawn as Pantry API 2.0 breaks ") {
		t.Fatalf("%+v", f)
	}
	if !strings.Contains(f.Lead, "Gone: GET /shopping-list") || !strings.Contains(f.Lead, "New on the list: POST /items/bulk") {
		t.Fatalf("lead %q", f.Lead)
	}
	if strings.Count(f.Deck, ";") != 2 || !strings.HasSuffix(f.Deck, ".") {
		t.Fatalf("deck %q", f.Deck)
	}
	if f.Stories[0].Level != diff.Breaking || f.Stories[len(f.Stories)-1].Level != diff.Info {
		t.Fatal("stories out of order")
	}
	for _, s := range f.Stories {
		if s.Op == "GET /shopping-list" && s.Headline != "Withdrawn" {
			t.Fatalf("%+v", s)
		}
	}
}

func TestQuietFronts(t *testing.T) {
	f := Write(compare(t, "1.0", "1.1"))
	if f.Kicker != "Caution" || f.Headline != "Pantry API 1.1 adds 1 endpoint and breaks nothing" {
		t.Fatalf("%+v", f)
	}
	f = Write(compare(t, "2.0", "2.0"))
	if f.Kicker != "No change" || len(f.Stories) != 0 {
		t.Fatalf("%+v", f)
	}
}

func TestWords(t *testing.T) {
	if plural(0, "a", "as") != "no as" || plural(1, "a", "as") != "1 a" || plural(3, "a", "as") != "3 as" {
		t.Fatal("plural")
	}
	if short("GET /x") != "/x" || capital("abc") != "Abc" {
		t.Fatal("helpers")
	}
}
