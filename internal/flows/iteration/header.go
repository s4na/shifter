// Package iteration describes range declarations in partial handler plans.
package iteration

import (
	"go/ast"
	"go/token"
	"go/types"
	"unicode/utf8"

	"github.com/s4na/shifter/internal/routes/gohandler"
)

// Header records the variables introduced by a range statement. A caller
// supplies the ordered pairs unless Strings holds the complete literal.
type Header struct {
	Index   string    `json:"index"`
	Value   string    `json:"value,omitempty"`
	Strings *[]string `json:"strings,omitempty"`
}

// Parse accepts fresh bindings only. Mutating the variables themselves or
// retaining their addresses would require state beyond a pair per iteration.
func Parse(p *gohandler.Package, loop *ast.RangeStmt) *Header {
	if loop.Tok != token.DEFINE || len(loop.Body.List) == 0 {
		return nil
	}
	name := func(x ast.Expr) string {
		id, ok := x.(*ast.Ident)
		if !ok || id.Name != "_" && (p.Info.Defs[id] == nil || p.Replaced(loop.Body, p.Info.Defs[id])) {
			return ""
		}
		return id.Name
	}
	index, value := name(loop.Key), name(loop.Value)
	if index == "" || loop.Value != nil && (value == "" || value == index) || index == "_" && value == "" {
		return nil
	}
	if t := p.Info.TypeOf(loop.X); t != nil {
		switch t.Underlying().(type) {
		case *types.Signature, *types.Chan:
			return nil
		}
	}
	return &Header{Index: index, Value: value, Strings: stringsOf(p, loop.X)}
}

// Indexed elements, conversions of a named type and dynamic calls stay
// with the caller. A present empty slice must be distinct from no literal.
func stringsOf(p *gohandler.Package, x ast.Expr) *[]string {
	literal, ok := ast.Unparen(x).(*ast.CompositeLit)
	if !ok {
		return nil
	}
	slice, ok := literal.Type.(*ast.ArrayType)
	if !ok || slice.Len != nil || !p.Same(slice.Elt, types.Universe.Lookup("string")) {
		return nil
	}
	values := make([]string, 0, len(literal.Elts))
	for _, e := range literal.Elts {
		value, ok := p.String(e)
		if !ok || !utf8.ValidString(value) {
			return nil
		}
		values = append(values, value)
	}
	return &values
}
