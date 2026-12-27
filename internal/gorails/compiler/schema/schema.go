// Package schema holds Go type descriptors shared by field lookup and Ruby generation.
package schema

import (
	"errors"
	"fmt"
	"go/ast"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// Quote emits a Ruby string literal. Escaping '#' prevents interpolation,
// including #@ and #$; byte escapes preserve Go strings that are not UTF-8.
func Quote(s string) string {
	var out strings.Builder
	out.WriteByte('"')
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b < ' ' || b > '~' || b == '#' || b == '"' || b == '\\' {
			fmt.Fprintf(&out, "\\x%02x", b)
		} else {
			out.WriteByte(b)
		}
	}
	out.WriteByte('"')
	return out.String()
}

type field struct {
	name, typ, tag string
	embedded       bool
}
type Table map[string]*Record

type Record struct {
	Alias  string
	fields []field
}

// Add stores a declaration in source order, retaining embedding and JSON tags.
func (r *Record) Add(names []*ast.Ident, typ, rawTag string) {
	tag := "nil"
	if v, ok := reflect.StructTag(rawTag).Lookup("json"); ok {
		tag = Quote(v)
	}
	if len(names) == 0 {
		base := strings.TrimPrefix(typ, "*")
		base = base[strings.LastIndexByte(base, '.')+1:]
		r.fields = append(r.fields, field{base, typ, tag, true})
	}
	for _, id := range names {
		r.fields = append(r.fields, field{id.Name, typ, tag, false})
	}
}

func (t Table) Descriptors() string {
	var b strings.Builder
	b.WriteString("@types = {}\n")
	for _, name := range slices.Sorted(maps.Keys(t)) {
		r := t[name]
		fmt.Fprintf(&b, "@types[%s] = ", Quote(name))
		if r.Alias != "" {
			b.WriteString(Quote(r.Alias) + "\n")
			continue
		}
		b.WriteString("[")
		for _, f := range r.fields {
			fmt.Fprintf(&b, "[%s,%s,%s,%t],", Quote(f.name), Quote(f.typ), f.tag, f.embedded)
		}
		b.WriteString("]\n")
	}
	return b.String()
}

func (t Table) Underlying(name string) (string, error) {
	for i := 0; i <= len(t); i++ {
		r := t[name]
		if r == nil || r.Alias == "" {
			return name, nil
		}
		name = r.Alias
	}
	return "", errors.New("cyclic type alias")
}
