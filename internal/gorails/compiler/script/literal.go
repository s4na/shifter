package script

import (
	"go/ast"
	"strings"

	"github.com/s4na/shifter/internal/gorails/compiler/schema"
)

// Composite emits nested values with the enclosing element's type when
// Go allows the element's literal type to be omitted.
func (w *Script) Composite(lit *ast.CompositeLit, typ string, emit func(ast.Expr) string) string {
	if base, pointer := strings.CutPrefix(typ, "*"); pointer {
		return "new_reference(" + schema.Quote(base) + ", " + w.Composite(lit, base, emit) + ")"
	}
	if typ == "" {
		w.program.Reject(lit, "missing composite type")
	}
	if !schema.ValidIndices(w.program.Underlying(typ), lit) {
		w.program.Reject(lit, "invalid fixed array indices")
	}
	var pairs []string
	element := w.program.Element(typ)
	for _, item := range lit.Elts {
		key := "nil"
		if pair, ok := item.(*ast.KeyValueExpr); ok {
			item = pair.Value
			if element == "" {
				id, ok := pair.Key.(*ast.Ident)
				if !ok {
					w.program.Reject(pair, "unsupported field")
				}
				key = schema.Quote(id.Name)
			} else {
				key = emit(pair.Key)
			}
		}
		var value string
		if inner, ok := item.(*ast.CompositeLit); ok && inner.Type == nil {
			value = w.Composite(inner, element, emit)
		} else {
			value = emit(item)
		}
		pairs = append(pairs, "["+key+", "+value+"]")
	}
	return "literal(" + schema.Quote(typ) + ", [" + strings.Join(pairs, ", ") + "])"
}
