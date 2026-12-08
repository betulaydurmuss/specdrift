// Package news turns a comparison into a front page: a headline, a deck,
// a lead paragraph and stories grouped by operation.
package news

import (
	"fmt"
	"sort"
	"strings"

	"github.com/betulaydurmuss/specdrift/internal/diff"
)

// Front is a front page.
type Front struct {
	Kicker   string  `json:"kicker"`
	Headline string  `json:"headline"`
	Deck     string  `json:"deck"`
	Lead     string  `json:"lead"`
	Stories  []Story `json:"stories"`
}

// Story is everything that happened to one operation, with the most
// serious change deciding where it is printed.
type Story struct {
	Op       string        `json:"operation"`
	Level    string        `json:"level"`
	Headline string        `json:"headline"`
	Changes  []diff.Change `json:"changes"`
}

// Write composes the front page for a comparison.
func Write(r *diff.Report) Front {
	f := Front{Stories: stories(r)}
	name := r.New.Title
	if name == "" {
		name = r.Old.Title
	}
	br, wa, in := r.Count(diff.Breaking), r.Count(diff.Warning), r.Count(diff.Info)
	added, removed := codes(r, "endpoint-added"), codes(r, "endpoint-removed")
	switch {
	case len(r.Changes) == 0:
		f.Kicker = "No change"
		f.Headline = fmt.Sprintf("Nothing moves in %s %s", name, r.New.Version)
		f.Deck = "Every operation reads exactly as it did in the last edition."
	case br > 0:
		f.Kicker = "Breaking"
		top := topBreaking(r)
		switch {
		case len(removed) > 0 && top.Code == "endpoint-removed":
			f.Headline = fmt.Sprintf("%s withdrawn as %s %s breaks %s", short(removed[0].Op), name, r.New.Version, plural(br, "contract", "contracts"))
		default:
			f.Headline = fmt.Sprintf("%s %s breaks %s across %s", name, r.New.Version, plural(br, "contract", "contracts"), plural(opsAt(r, diff.Breaking), "operation", "operations"))
		}
		f.Deck = deck(r, diff.Breaking)
	case wa > 0:
		f.Kicker = "Caution"
		f.Headline = fmt.Sprintf("%s %s changes nothing outright, but %s need a second look", name, r.New.Version, plural(wa, "change", "changes"))
		f.Deck = deck(r, diff.Warning)
	default:
		f.Kicker = "Additions"
		f.Headline = fmt.Sprintf("%s %s adds without breaking", name, r.New.Version)
		f.Deck = deck(r, diff.Info)
	}
	if len(added) > 0 && br == 0 {
		f.Headline = fmt.Sprintf("%s %s adds %s and breaks nothing", name, r.New.Version, plural(len(added), "endpoint", "endpoints"))
	}
	var lead []string
	lead = append(lead, fmt.Sprintf("Version %s of %s replaces %s with %s, %s and %s, touching %s of %d.",
		orDash(r.New.Version), name, orDash(r.Old.Version),
		plural(br, "breaking change", "breaking changes"), plural(wa, "warning", "warnings"), plural(in, "other change", "other changes"),
		plural(r.Touched, "operation", "operations"), max(r.Old.Ops, r.New.Ops)))
	if len(added) > 0 {
		lead = append(lead, fmt.Sprintf("New on the list: %s.", list(added)))
	}
	if len(removed) > 0 {
		lead = append(lead, fmt.Sprintf("Gone: %s.", list(removed)))
	}
	f.Lead = strings.Join(lead, " ")
	return f
}

func stories(r *diff.Report) []Story {
	order, groups := r.ByOp()
	var out []Story
	for _, op := range order {
		cs := groups[op]
		s := Story{Op: op, Level: cs[0].Level, Changes: cs}
		s.Headline = storyHeadline(cs)
		out = append(out, s)
	}
	rank := map[string]int{diff.Breaking: 0, diff.Warning: 1, diff.Info: 2}
	sort.SliceStable(out, func(i, j int) bool {
		if rank[out[i].Level] != rank[out[j].Level] {
			return rank[out[i].Level] < rank[out[j].Level]
		}
		return len(out[i].Changes) > len(out[j].Changes)
	})
	return out
}

func storyHeadline(cs []diff.Change) string {
	c := cs[0]
	switch c.Code {
	case "endpoint-removed":
		return "Withdrawn"
	case "endpoint-added":
		return "New endpoint"
	case "endpoint-deprecated":
		return "Marked for withdrawal"
	}
	if len(cs) == 1 {
		return capital(c.Message)
	}
	return fmt.Sprintf("%s, and %s", capital(c.Message), plural(len(cs)-1, "more change", "more changes"))
}

func topBreaking(r *diff.Report) diff.Change {
	for _, c := range r.Changes {
		if c.Level == diff.Breaking && c.Code == "endpoint-removed" {
			return c
		}
	}
	for _, c := range r.Changes {
		if c.Level == diff.Breaking {
			return c
		}
	}
	return diff.Change{}
}

// deck names up to three distinct changes of a level, each once even if it
// repeats across operations.
func deck(r *diff.Report, level string) string {
	seen := map[string]bool{}
	var parts []string
	for _, c := range r.Changes {
		if c.Level != level || c.Code == "version-changed" {
			continue
		}
		msg := subject(c) + c.Message
		key := c.Code + msg
		if seen[key] {
			continue
		}
		seen[key] = true
		if c.Op != "" && c.Code != "endpoint-removed" && c.Code != "endpoint-added" {
			msg += " on " + c.Op
		} else if c.Op != "" {
			msg = c.Op + ": " + msg
		}
		parts = append(parts, msg)
		if len(parts) == 3 {
			break
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return capital(strings.Join(parts, "; ")) + "."
}

func codes(r *diff.Report, code string) []diff.Change {
	var out []diff.Change
	for _, c := range r.Changes {
		if c.Code == code {
			out = append(out, c)
		}
	}
	return out
}

func opsAt(r *diff.Report, level string) int {
	ops := map[string]bool{}
	for _, c := range r.Changes {
		if c.Level == level && c.Op != "" {
			ops[c.Op] = true
		}
	}
	return len(ops)
}

func list(cs []diff.Change) string {
	var ops []string
	for _, c := range cs {
		ops = append(ops, c.Op)
	}
	if len(ops) > 4 {
		return strings.Join(ops[:4], ", ") + fmt.Sprintf(" and %d more", len(ops)-4)
	}
	return strings.Join(ops, ", ")
}

// short drops the method from "GET /shopping-list".
func short(op string) string {
	if _, p, ok := strings.Cut(op, " "); ok {
		return p
	}
	return op
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	if n == 0 {
		return "no " + many
	}
	return fmt.Sprintf("%d %s", n, many)
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// subject names what a change is about when its message does not: "may
// now be null" becomes "barcode may now be null".
func subject(c diff.Change) string {
	where := c.Where
	if i := strings.LastIndex(where, ": "); i >= 0 {
		where = where[i+2:]
	}
	if i := strings.LastIndexAny(where, ". "); i >= 0 {
		where = where[i+1:]
	}
	where = strings.Trim(where, "[]{}*")
	if where == "" || strings.Contains(c.Message, where) || c.Op == "" {
		return ""
	}
	return where + " "
}
