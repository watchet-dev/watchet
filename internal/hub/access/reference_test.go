package access_test

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

const referencePath = "../../../docs/api-reference.md"

const referenceIntro = `# API reference

Every route an [API token](api.md) opens, with the fields it takes and returns. This file is written from the code by
` + "`UPDATE_API_REFERENCE=1 go test ./internal/hub/access -run S26_DOC_1`" + ` and checked by the same test: do not edit it.

Paths start with ` + "`/api/watchet/w/{workspace}`" + `. A field marked "optional" may be missing; "or null" means the field is
there without a value. Fields that end in ` + "`_ms`" + ` are Unix times in milliseconds.
`

// compareReference writes the reference when asked to, and otherwise fails when the committed one differs.
func compareReference(t *testing.T, s *recordedShapes) {
	t.Helper()
	got := renderReference(s)
	if os.Getenv("UPDATE_API_REFERENCE") != "" {
		if err := os.WriteFile(referencePath, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(referencePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) == got {
		return
	}
	now := map[string]bool{}
	for line := range strings.Lines(got) {
		now[line] = true
	}
	for line := range strings.Lines(string(data)) {
		if !now[line] {
			t.Errorf("gone or changed, which breaks scripts: %s", strings.TrimSpace(line))
		}
	}
	t.Error("docs/api-reference.md differs from the code: write it again with UPDATE_API_REFERENCE=1, and name a breaking change in the changelog")
}

type reference struct {
	types map[string]reflect.Type
	order []string
}

func renderReference(s *recordedShapes) string {
	ref := &reference{types: map[string]reflect.Type{}}
	var routes strings.Builder
	patterns := slices.SortedFunc(maps.Keys(s.docs), func(a, b string) int {
		_, pa, _ := strings.Cut(a, " ")
		_, pb, _ := strings.Cut(b, " ")
		return cmp.Or(cmp.Compare(pa, pb), cmp.Compare(a, b))
	})
	area := ""
	for _, pattern := range patterns {
		method, path, _ := strings.Cut(pattern, " ")
		path = strings.TrimPrefix(path, "/api/watchet/w/{ws}")
		if first := strings.Split(path, "/")[1]; first != area {
			area = first
			fmt.Fprintf(&routes, "\n## %s\n", area)
		}
		ref.route(&routes, method+" "+path, s.docs[pattern], s.in[pattern], s.out[pattern])
	}
	var out strings.Builder
	out.WriteString(referenceIntro + routes.String() + "\n## Types\n")
	for i := 0; i < len(ref.order); i++ { // rendering a type may add more
		name := ref.order[i]
		fmt.Fprintf(&out, "\n### %s\n\n", name)
		ref.fields(&out, ref.types[name], "")
	}
	return out.String()
}

func (ref *reference) route(w *strings.Builder, title string, info httpx.RouteInfo, in, out reflect.Type) {
	fmt.Fprintf(w, "\n### %s\n\n%s.\n\n", title, info.Doc.Summary)
	if key, ok := strings.CutPrefix(info.Policy, "Permitted("); ok {
		fmt.Fprintf(w, "- Needs: `%s`\n", strings.TrimSuffix(key, ")"))
	}
	if len(info.Doc.Query) > 0 {
		fmt.Fprintf(w, "- Query: `%s`\n", strings.Join(info.Doc.Query, "`, `"))
	}
	if info.Doc.Fields != nil {
		w.WriteString("- Body, any of:\n")
		for _, name := range info.Doc.Fields() {
			if t := field(out, name); t != nil {
				fmt.Fprintf(w, "  - `%s`: %s\n", name, ref.name(t))
			} else {
				fmt.Fprintf(w, "  - `%s`\n", name)
			}
		}
	} else {
		ref.shape(w, "Body", in)
	}
	if out == nil {
		w.WriteString("- Answer: no JSON body\n")
		return
	}
	ref.shape(w, "Answer", out)
}

func (ref *reference) shape(w *strings.Builder, label string, t reflect.Type) {
	if t == nil {
		return
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || named(t) {
		fmt.Fprintf(w, "- %s: %s\n", label, ref.name(t))
		return
	}
	fmt.Fprintf(w, "- %s:\n", label)
	ref.fields(w, t, "  ")
}

// field returns the type of a field of an answer, nil without it: a body that is a map sets the fields its answer shows.
func field(t reflect.Type, name string) reflect.Type {
	t = element(t)
	for _, f := range reflect.VisibleFields(t) {
		if tag, _, _ := strings.Cut(f.Tag.Get("json"), ","); tag == name {
			return f.Type
		}
	}
	return nil
}

// named reports whether a struct gets a section of its own under "Types".
func named(t reflect.Type) bool {
	return t.Name() != "" && t.Name()[0] >= 'A' && t.Name()[0] <= 'Z' && !strings.Contains(t.Name(), "[")
}

func (ref *reference) fields(w *strings.Builder, t reflect.Type, indent string) {
	for f := range t.Fields() {
		tag, options, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Anonymous && tag == "" {
			inner := f.Type
			if inner.Kind() == reflect.Pointer {
				inner = inner.Elem()
			}
			ref.fields(w, inner, indent)
			continue
		}
		if tag == "-" || !f.IsExported() {
			continue
		}
		optional := ""
		if strings.Contains(options, "omit") {
			optional = ", optional"
		}
		fmt.Fprintf(w, "%s- `%s`: %s%s\n", indent, cmp.Or(tag, f.Name), ref.name(f.Type), optional)
		if inner := element(f.Type); inner.Kind() == reflect.Struct && !named(inner) && wrapped(inner) == nil && !opaque(inner) {
			ref.fields(w, inner, indent+"  ")
		}
	}
}

func element(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	return t
}

// opaque reports whether a type writes its JSON by itself. One that has tagged fields only adds to them.
func opaque(t reflect.Type) bool {
	if t.Kind() == reflect.Struct && slices.ContainsFunc(reflect.VisibleFields(t), func(f reflect.StructField) bool { return f.Tag.Get("json") != "" }) {
		return false
	}
	marshaler := reflect.TypeFor[json.Marshaler]()
	return t.Implements(marshaler) || reflect.PointerTo(t).Implements(marshaler)
}

// wrapped returns the type inside a body field that remembers whether it was sent, nil for any other struct.
func wrapped(t reflect.Type) reflect.Type {
	if t.Kind() != reflect.Struct {
		return nil
	}
	if f, ok := t.FieldByName("value"); ok {
		return f.Type
	}
	return nil
}

func (ref *reference) name(t reflect.Type) string {
	if t == reflect.TypeFor[json.RawMessage]() || t.Kind() == reflect.Interface {
		return "any JSON"
	}
	switch t.Kind() {
	case reflect.Pointer:
		return ref.name(t.Elem()) + " or null"
	case reflect.Slice, reflect.Array:
		return "list of " + ref.name(t.Elem())
	case reflect.Map:
		return "object of " + ref.name(t.Elem()) + " by name or ID"
	case reflect.Bool:
		return "boolean"
	case reflect.String:
		return "string"
	case reflect.Float32, reflect.Float64:
		return "number"
	case reflect.Struct:
	default:
		return "integer"
	}
	if inner := wrapped(t); inner != nil {
		return ref.name(inner)
	}
	if opaque(t) {
		return "any JSON"
	}
	if !named(t) {
		return "object"
	}
	name := strings.TrimPrefix(t.String(), "api.")
	if _, known := ref.types[name]; !known {
		ref.types[name] = t
		ref.order = append(ref.order, name)
	}
	return fmt.Sprintf("[%s](#%s)", name, strings.ToLower(strings.ReplaceAll(name, ".", "")))
}
