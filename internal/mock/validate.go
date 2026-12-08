package mock

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/betulaydurmuss/specdrift/internal/spec"
)

// MaxProblems bounds how many problems one request reports.
const MaxProblems = 20

type validator struct {
	problems []string
	request  bool
	depth    int
}

func (v *validator) fail(path, format string, a ...any) {
	if len(v.problems) < MaxProblems {
		v.problems = append(v.problems, path+": "+fmt.Sprintf(format, a...))
	}
}

var (
	patMu    sync.Mutex
	patCache = map[string]*regexp.Regexp{}
)

func pattern(p string) *regexp.Regexp {
	patMu.Lock()
	defer patMu.Unlock()
	if re, ok := patCache[p]; ok {
		return re
	}
	re, err := regexp.Compile(p)
	if err != nil {
		re = nil
	}
	patCache[p] = re
	return re
}

// Validate checks a decoded JSON value against a schema and returns what
// does not match, each problem prefixed with its place under root. In a request, read-only properties are not expected; in a
// response, write-only ones are not.
func Validate(value any, s *spec.Schema, request bool, root string) []string {
	v := &validator{request: request}
	v.check(value, s, root)
	return v.problems
}

func (v *validator) check(value any, s *spec.Schema, path string) {
	if s == nil || len(v.problems) >= MaxProblems {
		return
	}
	v.depth++
	defer func() { v.depth-- }()
	if v.depth > spec.MaxDepth {
		return
	}
	s = spec.Flatten(s)
	if value == nil {
		if !s.Nullable && s.Type != "" && s.Type != "null" {
			v.fail(path, "must not be null")
		}
		return
	}
	if len(s.OneOf) > 0 {
		n := 0
		for _, alt := range s.OneOf {
			if len(Validate(value, alt, v.request, path)) == 0 {
				n++
			}
		}
		if n != 1 {
			v.fail(path, "must match exactly one of %d alternatives, matches %d", len(s.OneOf), n)
		}
		return
	}
	if len(s.AnyOf) > 0 {
		for _, alt := range s.AnyOf {
			if len(Validate(value, alt, v.request, path)) == 0 {
				return
			}
		}
		v.fail(path, "matches none of %d alternatives", len(s.AnyOf))
		return
	}
	if len(s.Enum) > 0 {
		ok := false
		for _, e := range s.Enum {
			if fmt.Sprint(e) == fmt.Sprint(value) {
				ok = true
			}
		}
		if !ok {
			v.fail(path, "%s is not one of %s", show(value), enumList(s.Enum))
			return
		}
	}
	switch s.Type {
	case "object":
		m, ok := value.(map[string]any)
		if !ok {
			v.fail(path, "want an object, got %s", kind(value))
			return
		}
		v.object(m, s, path)
	case "array":
		l, ok := value.([]any)
		if !ok {
			v.fail(path, "want an array, got %s", kind(value))
			return
		}
		if s.MinItems != nil && len(l) < *s.MinItems {
			v.fail(path, "has %d items, at least %d needed", len(l), *s.MinItems)
		}
		if s.MaxItems != nil && len(l) > *s.MaxItems {
			v.fail(path, "has %d items, at most %d allowed", len(l), *s.MaxItems)
		}
		for i, it := range l {
			v.check(it, s.Items, fmt.Sprintf("%s[%d]", path, i))
		}
	case "string":
		str, ok := value.(string)
		if !ok {
			v.fail(path, "want a string, got %s", kind(value))
			return
		}
		v.str(str, s, path)
	case "integer", "number":
		f, ok := value.(float64)
		if !ok {
			v.fail(path, "want a number, got %s", kind(value))
			return
		}
		if s.Type == "integer" && f != math.Trunc(f) {
			v.fail(path, "want an integer, got %s", show(value))
			return
		}
		v.num(f, s, path)
	case "boolean":
		if _, ok := value.(bool); !ok {
			v.fail(path, "want true or false, got %s", kind(value))
		}
	case "":
		if m, ok := value.(map[string]any); ok && len(s.Props) > 0 {
			v.object(m, s, path)
		}
	}
}

func (v *validator) object(m map[string]any, s *spec.Schema, path string) {
	for _, r := range s.Required {
		p := s.Prop(r)
		if p != nil && (v.request && p.ReadOnly || !v.request && p.WriteOnly) {
			continue
		}
		if _, ok := m[r]; !ok {
			v.fail(join(path, r), "required property is missing")
		}
	}
	for k, val := range m {
		p := s.Prop(k)
		switch {
		case p != nil:
			if v.request && p.ReadOnly {
				continue // servers ignore read-only properties they are sent
			}
			v.check(val, p, join(path, k))
		case s.Extra != nil:
			v.check(val, s.Extra, join(path, k))
		case s.NoExtra:
			v.fail(join(path, k), "unknown property")
		}
	}
}

func (v *validator) str(str string, s *spec.Schema, path string) {
	n := utf8.RuneCountInString(str)
	if s.MinLen != nil && n < *s.MinLen {
		v.fail(path, "%d characters, at least %d needed", n, *s.MinLen)
	}
	if s.MaxLen != nil && n > *s.MaxLen {
		v.fail(path, "%d characters, at most %d allowed", n, *s.MaxLen)
	}
	if s.Pattern != "" {
		if re := pattern(s.Pattern); re != nil && !re.MatchString(str) {
			v.fail(path, "%s does not match %s", show(str), s.Pattern)
		}
	}
	if msg := checkFormat(s.Format, str); msg != "" {
		v.fail(path, "%s is not %s", show(str), msg)
	}
}

var (
	uuidRe  = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

func checkFormat(format, s string) string {
	switch format {
	case "date":
		if _, err := time.Parse("2006-01-02", s); err != nil {
			return "a date (YYYY-MM-DD)"
		}
	case "date-time":
		if _, err := time.Parse(time.RFC3339, s); err != nil {
			return "an RFC 3339 date-time"
		}
	case "uuid":
		if !uuidRe.MatchString(s) {
			return "a UUID"
		}
	case "email":
		if !emailRe.MatchString(s) {
			return "an email address"
		}
	}
	return ""
}

func (v *validator) num(f float64, s *spec.Schema, path string) {
	if s.Min != nil && (f < *s.Min || s.ExclMin && f == *s.Min) {
		v.fail(path, "%s is below the minimum %s", show(f), show(*s.Min))
	}
	if s.Max != nil && (f > *s.Max || s.ExclMax && f == *s.Max) {
		v.fail(path, "%s is above the maximum %s", show(f), show(*s.Max))
	}
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func kind(v any) string {
	switch v.(type) {
	case map[string]any:
		return "an object"
	case []any:
		return "an array"
	case string:
		return "a string"
	case float64:
		return "a number"
	case bool:
		return "a boolean"
	case nil:
		return "null"
	}
	return fmt.Sprintf("%T", v)
}

func show(v any) string {
	switch x := v.(type) {
	case string:
		if len(x) > 40 {
			x = x[:40] + "..."
		}
		return strconv.Quote(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

func enumList(vs []any) string {
	parts := make([]string, len(vs))
	for i, e := range vs {
		parts[i] = show(e)
	}
	return strings.Join(parts, ", ")
}

// Coerce turns a query, path or header string into the type its schema
// asks for, so it can be validated like JSON. Arrays accept repeated
// values or one comma-separated value.
func Coerce(raw []string, s *spec.Schema) (any, string) {
	s = spec.Flatten(s)
	if s == nil {
		return first(raw), ""
	}
	if s.Type == "array" {
		var parts []string
		for _, r := range raw {
			parts = append(parts, strings.Split(r, ",")...)
		}
		out := make([]any, 0, len(parts))
		for _, p := range parts {
			v, msg := Coerce([]string{p}, s.Items)
			if msg != "" {
				return nil, msg
			}
			out = append(out, v)
		}
		return out, ""
	}
	r := first(raw)
	switch s.Type {
	case "integer", "number":
		f, err := strconv.ParseFloat(r, 64)
		if err != nil {
			return nil, fmt.Sprintf("%s is not a number", strconv.Quote(r))
		}
		return f, ""
	case "boolean":
		b, err := strconv.ParseBool(r)
		if err != nil {
			return nil, fmt.Sprintf("%s is not true or false", strconv.Quote(r))
		}
		return b, ""
	}
	return r, ""
}

func first(raw []string) string {
	if len(raw) == 0 {
		return ""
	}
	return raw[0]
}
