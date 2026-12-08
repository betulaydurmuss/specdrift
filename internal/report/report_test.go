package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/betulaydurmuss/specdrift/internal/diff"
	"github.com/betulaydurmuss/specdrift/internal/spec"
)

func compare(t *testing.T) *diff.Report {
	t.Helper()
	a, err := spec.Load("../demo/specs/pantry-1.1.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b, err := spec.Load("../demo/specs/pantry-2.0.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return diff.Compare(a, b)
}

func TestDiffText(t *testing.T) {
	var b bytes.Buffer
	if err := Diff(&b, compare(t), Options{Min: diff.Breaking}); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.HasPrefix(out, "Pantry API 1.1 -> 2.0: ") || !strings.Contains(out, "\nGET /shopping-list\n  BREAKING  -") {
		t.Fatalf("%s", out)
	}
	if strings.Contains(out, "WARNING") || strings.Contains(out, "INFO") {
		t.Fatal("min level not applied")
	}
}

func TestDiffMarkdown(t *testing.T) {
	var b bytes.Buffer
	if err := Diff(&b, compare(t), Options{Format: "markdown"}); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{"## Pantry API 1.1 → 2.0", "### `GET /shopping-list`", "- **breaking**: endpoint removed", "### Document", "`header parameter X-Household`"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

func TestDiffJSON(t *testing.T) {
	var b bytes.Buffer
	if err := Diff(&b, compare(t), Options{Format: "json", Min: diff.Warning}); err != nil {
		t.Fatal(err)
	}
	var r diff.Report
	if err := json.Unmarshal(b.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if r.Count(diff.Info) != 0 || r.Count(diff.Breaking) == 0 || r.New.Version != "2.0" {
		t.Fatalf("%+v", r)
	}
	if err := Diff(&b, compare(t), Options{Format: "yaml"}); err == nil {
		t.Fatal("unknown format accepted")
	}
}

func TestCheck(t *testing.T) {
	s, err := spec.Load("../spec/testdata/shop.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range Formats {
		var b bytes.Buffer
		if err := Check(&b, s, Options{Format: f, Min: spec.Warning}); err != nil {
			t.Fatal(err)
		}
		out := b.String()
		if !strings.Contains(out, "getItem") || strings.Contains(out, "never used") {
			t.Errorf("%s:\n%s", f, out)
		}
	}
}

func TestMarkdownEscapes(t *testing.T) {
	if got := md("a|b *c* <d>"); got != `a\|b \*c\* &lt;d&gt;` {
		t.Fatal(got)
	}
}
