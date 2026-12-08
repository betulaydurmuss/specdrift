// Package report writes comparisons and description checks as text,
// Markdown or JSON.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/betulaydurmuss/specdrift/internal/diff"
	"github.com/betulaydurmuss/specdrift/internal/spec"
)

// Formats accepted by Diff and Check.
var Formats = []string{"text", "markdown", "json"}

// Options choose what is written.
type Options struct {
	Format string
	// Min is the least serious level shown: breaking, warning or info.
	Min string
}

func rank(level string) int {
	switch level {
	case diff.Breaking, spec.Error:
		return 0
	case diff.Warning: // the same word as spec.Warning
		return 1
	}
	return 2
}

func filter(cs []diff.Change, min string) []diff.Change {
	if min == "" {
		return cs
	}
	var out []diff.Change
	for _, c := range cs {
		if rank(c.Level) <= rank(min) {
			out = append(out, c)
		}
	}
	return out
}

// Diff writes a comparison.
func Diff(w io.Writer, r *diff.Report, opt Options) error {
	shown := *r
	shown.Changes = filter(r.Changes, opt.Min)
	if shown.Changes == nil {
		shown.Changes = []diff.Change{}
	}
	switch opt.Format {
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(shown)
	case "markdown":
		return diffMarkdown(w, &shown, r)
	case "text", "":
		return diffText(w, &shown, r)
	}
	return fmt.Errorf("format %q: want text, markdown or json", opt.Format)
}

func headline(r *diff.Report) string {
	return fmt.Sprintf("%s %s -> %s: %d breaking, %d warnings, %d other changes across %d operations",
		title(r), orDash(r.Old.Version), orDash(r.New.Version),
		r.Count(diff.Breaking), r.Count(diff.Warning), r.Count(diff.Info), r.Touched)
}

func title(r *diff.Report) string {
	if r.New.Title != "" {
		return r.New.Title
	}
	return r.Old.Title
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func diffText(w io.Writer, shown, full *diff.Report) error {
	fmt.Fprintln(w, headline(full))
	if len(shown.Changes) == 0 {
		fmt.Fprintln(w, "\nno changes to show")
		return nil
	}
	order, groups := shown.ByOp()
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	for _, op := range order {
		name := op
		if name == "" {
			name = "(document)"
		}
		fmt.Fprintf(tw, "\n%s\n", name)
		for _, c := range groups[op] {
			where := c.Where
			if where == "" {
				where = "-"
			}
			fmt.Fprintf(tw, "  %s\t%s\t%s\n", strings.ToUpper(c.Level), where, c.Message)
		}
	}
	return tw.Flush()
}

var badge = map[string]string{diff.Breaking: "**breaking**", diff.Warning: "warning", diff.Info: "info"}

func diffMarkdown(w io.Writer, shown, full *diff.Report) error {
	fmt.Fprintf(w, "## %s %s → %s\n\n", md(title(full)), md(orDash(full.Old.Version)), md(orDash(full.New.Version)))
	fmt.Fprintf(w, "| Breaking | Warnings | Other | Operations changed |\n|---:|---:|---:|---:|\n| %d | %d | %d | %d |\n",
		full.Count(diff.Breaking), full.Count(diff.Warning), full.Count(diff.Info), full.Touched)
	if len(shown.Changes) == 0 {
		fmt.Fprintln(w, "\nNo changes to show.")
		return nil
	}
	order, groups := shown.ByOp()
	for _, op := range order {
		name := "Document"
		if op != "" {
			name = "`" + op + "`"
		}
		fmt.Fprintf(w, "\n### %s\n\n", name)
		for _, c := range groups[op] {
			where := ""
			if c.Where != "" {
				where = " `" + strings.ReplaceAll(c.Where, "`", "'") + "`"
			}
			fmt.Fprintf(w, "- %s%s: %s\n", badge[c.Level], where, md(c.Message))
		}
	}
	return nil
}

// md escapes characters Markdown would read as formatting.
func md(s string) string {
	r := strings.NewReplacer("|", `\|`, "*", `\*`, "_", `\_`, "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}

// Check writes the problems found in a description.
func Check(w io.Writer, s *spec.Spec, opt Options) error {
	var shown []*spec.Problem
	for _, p := range s.Problems {
		if opt.Min == "" || rank(p.Severity) <= rank(opt.Min) {
			shown = append(shown, p)
		}
	}
	switch opt.Format {
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		if shown == nil {
			shown = []*spec.Problem{}
		}
		return enc.Encode(struct {
			Title      string          `json:"title"`
			Version    string          `json:"version"`
			Operations int             `json:"operations"`
			Schemas    int             `json:"schemas"`
			Problems   []*spec.Problem `json:"problems"`
		}{s.Title, s.Version, len(s.Ops), len(s.Schemas), shown})
	case "markdown":
		fmt.Fprintf(w, "## %s %s\n\n%d operations, %d schemas: %d errors, %d warnings, %d notes\n",
			md(s.Title), md(s.Version), len(s.Ops), len(s.Schemas), s.Count(spec.Error), s.Count(spec.Warning), s.Count(spec.Info))
		for _, p := range shown {
			fmt.Fprintf(w, "\n- **%s** `%s`: %s", p.Severity, p.Where, md(p.Message))
			if p.Line > 0 {
				fmt.Fprintf(w, " (line %d)", p.Line)
			}
		}
		if len(shown) > 0 {
			fmt.Fprintln(w)
		}
		return nil
	case "text", "":
		fmt.Fprintf(w, "%s %s: %d operations, %d schemas, %d errors, %d warnings, %d notes\n",
			s.Title, s.Version, len(s.Ops), len(s.Schemas), s.Count(spec.Error), s.Count(spec.Warning), s.Count(spec.Info))
		if len(shown) == 0 {
			return nil
		}
		fmt.Fprintln(w)
		tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
		for _, p := range shown {
			line := ""
			if p.Line > 0 {
				line = fmt.Sprintf("line %d", p.Line)
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", strings.ToUpper(p.Severity), line, p.Where, p.Message)
		}
		return tw.Flush()
	}
	return fmt.Errorf("format %q: want text, markdown or json", opt.Format)
}
