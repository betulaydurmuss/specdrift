package mock

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/betulaydurmuss/specdrift/internal/spec"
)

// Generator invents values that satisfy a schema. The same seed gives the
// same values, so a mock answers the same request the same way.
type Generator struct {
	rng   *rand.Rand
	depth int
	// Now anchors invented dates.
	Now time.Time
}

// NewGenerator seeds a generator from a string such as a request path.
func NewGenerator(seed string, now time.Time) *Generator {
	h := fnv.New64a()
	_, _ = h.Write([]byte(seed))
	s := h.Sum64()
	return &Generator{rng: rand.New(rand.NewPCG(s, s^0x5bd1e995)), Now: now} //nolint:gosec // invented data
}

// MaxDepth bounds how far generation follows nested and recursive schemas.
const MaxDepth = 4

// Value returns a value for s. Examples in the schema win over invention.
func (g *Generator) Value(s *spec.Schema, name string) any {
	if s == nil {
		return nil
	}
	g.depth++
	defer func() { g.depth-- }()
	s = spec.Flatten(s)
	if s.Example != nil {
		return s.Example
	}
	if s.Default != nil {
		return s.Default
	}
	if len(s.Enum) > 0 {
		return s.Enum[g.rng.IntN(len(s.Enum))]
	}
	if len(s.OneOf) > 0 {
		return g.Value(s.OneOf[0], name)
	}
	if len(s.AnyOf) > 0 {
		return g.Value(s.AnyOf[0], name)
	}
	if g.depth > MaxDepth {
		if s.Type == "array" {
			return []any{}
		}
		return nil
	}
	switch s.Type {
	case "object", "":
		if len(s.Props) == 0 && s.Type == "" {
			return nil
		}
		out := map[string]any{}
		for _, p := range s.Props {
			if p.Schema != nil && p.Schema.WriteOnly {
				continue
			}
			// Optional properties of recursive types stop early.
			if g.depth >= MaxDepth-1 && !s.IsRequired(p.Name) {
				continue
			}
			out[p.Name] = g.Value(p.Schema, p.Name)
		}
		return out
	case "array":
		n := 2 + g.rng.IntN(2)
		if s.MinItems != nil && n < *s.MinItems {
			n = *s.MinItems
		}
		if s.MaxItems != nil && n > *s.MaxItems {
			n = *s.MaxItems
		}
		if g.depth >= MaxDepth-1 {
			n = min(n, 1)
		}
		out := make([]any, n)
		for i := range out {
			out[i] = g.Value(s.Items, strings.TrimSuffix(name, "s"))
		}
		return out
	case "integer":
		return float64(g.integer(s))
	case "number":
		lo, hi := bounds(s, 0, 100)
		v := lo + g.rng.Float64()*(hi-lo)
		return math.Round(v*100) / 100
	case "boolean":
		return g.rng.IntN(2) == 1
	case "string":
		return g.str(s, name)
	}
	return nil
}

func bounds(s *spec.Schema, lo, hi float64) (float64, float64) {
	if s.Min != nil {
		lo = *s.Min
		if s.ExclMin {
			lo++
		}
		if s.Max == nil {
			hi = lo + 100
		}
	}
	if s.Max != nil {
		hi = *s.Max
		if s.ExclMax {
			hi--
		}
		if s.Min == nil && hi < lo {
			lo = hi - 100
		}
	}
	if hi < lo {
		hi = lo
	}
	return lo, hi
}

func (g *Generator) integer(s *spec.Schema) int64 {
	lo, hi := bounds(s, 1, 100)
	l, h := int64(math.Ceil(lo)), int64(math.Floor(hi))
	if h < l {
		return l
	}
	return l + g.rng.Int64N(h-l+1)
}

var (
	words  = []string{"amber", "basil", "cedar", "delta", "ember", "fjord", "garnet", "harbor", "indigo", "juniper", "kestrel", "linden"}
	names  = []string{"Ada Brennan", "Kemal Arslan", "Noor Haddad", "Lucia Ferro", "Tomasz Wilk", "Aiko Tanaka", "Selin Kaya", "Owen Price"}
	cities = []string{"Izmir", "Porto", "Gdansk", "Valencia", "Tbilisi", "Ljubljana"}
)

func (g *Generator) pick(xs []string) string { return xs[g.rng.IntN(len(xs))] }

func (g *Generator) str(s *spec.Schema, name string) string {
	n := strings.ToLower(name)
	var out string
	switch s.Format {
	case "uuid":
		b := make([]byte, 16)
		for i := range b {
			b[i] = byte(g.rng.IntN(256))
		}
		b[6] = b[6]&0x0f | 0x40
		b[8] = b[8]&0x3f | 0x80
		return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
	case "date":
		return g.Now.AddDate(0, 0, g.rng.IntN(60)-20).Format("2006-01-02")
	case "date-time":
		return g.Now.Add(-time.Duration(g.rng.IntN(72*3600)) * time.Second).UTC().Format(time.RFC3339)
	case "email":
		return strings.ToLower(strings.ReplaceAll(g.pick(names), " ", ".")) + "@example.com"
	case "uri", "url":
		return "https://example.com/" + g.pick(words)
	case "duration":
		return fmt.Sprintf("PT%dM", 5+g.rng.IntN(55))
	case "ipv4":
		return fmt.Sprintf("192.0.2.%d", 1+g.rng.IntN(254))
	}
	switch {
	case n == "id" || strings.HasSuffix(n, "_id") || strings.HasSuffix(n, "id") && len(n) > 2:
		out = fmt.Sprintf("%s-%d", g.pick(words), 100+g.rng.IntN(900))
	case strings.Contains(n, "email"):
		out = strings.ToLower(strings.ReplaceAll(g.pick(names), " ", ".")) + "@example.com"
	case n == "name" || strings.HasSuffix(n, "name") || n == "author":
		out = g.pick(names)
	case strings.Contains(n, "city"):
		out = g.pick(cities)
	case strings.Contains(n, "url") || strings.Contains(n, "link"):
		out = "https://example.com/" + g.pick(words)
	case n == "message" || n == "description" || n == "summary":
		out = "The " + g.pick(words) + " " + g.pick(words) + " is ready."
	default:
		out = g.pick(words)
	}
	if s.MaxLen != nil && len(out) > *s.MaxLen {
		out = out[:*s.MaxLen]
	}
	for s.MinLen != nil && len(out) < *s.MinLen {
		out += "x"
	}
	if s.Pattern != "" {
		if re := pattern(s.Pattern); re != nil && !re.MatchString(out) {
			out = fromPattern(s.Pattern, g)
		}
	}
	return out
}

// fromPattern handles the common shapes of pattern: a character class with
// a repeat count, optionally anchored. Anything else gets a placeholder.
func fromPattern(p string, g *Generator) string {
	body := strings.TrimSuffix(strings.TrimPrefix(p, "^"), "$")
	var b strings.Builder
	for i := 0; i < len(body); {
		var set string
		switch {
		case body[i] == '[':
			end := strings.IndexByte(body[i:], ']')
			if end < 0 {
				return "x"
			}
			set = expand(body[i+1 : i+end])
			i += end + 1
		case body[i] == '\\' && i+1 < len(body) && body[i+1] == 'd':
			set = "0123456789"
			i += 2
		default:
			set = string(body[i])
			i++
		}
		count := 1
		if i < len(body) {
			switch body[i] {
			case '+':
				count = 3
				i++
			case '*', '?':
				count = 1
				i++
			case '{':
				end := strings.IndexByte(body[i:], '}')
				if end < 0 {
					return "x"
				}
				var lo, hi int
				if _, err := fmt.Sscanf(body[i+1:i+end], "%d,%d", &lo, &hi); err != nil {
					if _, err := fmt.Sscanf(body[i+1:i+end], "%d", &lo); err != nil {
						return "x"
					}
					hi = lo
				}
				count = lo + g.rng.IntN(max(1, hi-lo+1))
				i += end + 1
			}
		}
		if set == "" {
			return "x"
		}
		for range count {
			b.WriteByte(set[g.rng.IntN(len(set))])
		}
	}
	return b.String()
}

func expand(class string) string {
	var b strings.Builder
	for i := 0; i < len(class); i++ {
		if i+2 < len(class) && class[i+1] == '-' {
			for c := class[i]; c <= class[i+2]; c++ {
				b.WriteByte(c)
			}
			i += 2
			continue
		}
		b.WriteByte(class[i])
	}
	return b.String()
}
