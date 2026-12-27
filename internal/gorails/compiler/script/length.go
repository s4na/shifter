package script

import (
	"go/ast"
	"go/token"
	"strings"

	"github.com/s4na/shifter/internal/gorails/compiler/model"
	"github.com/s4na/shifter/internal/gorails/compiler/schema"
)

// ArrayLength reports the constant length when Go does not evaluate x.
// Conversions are not calls. Reject nested built-ins whose constant status
// cannot be inferred here, rather than guessing whether to skip effects.
func (w *Script) ArrayLength(x ast.Expr) string {
	p := w.program
	kind := p.Underlying(p.Result(x, 0))
	if !schema.FixedArray(kind) {
		return ""
	}
	for node := range ast.Preorder(x) {
		switch n := node.(type) {
		case *ast.UnaryExpr:
			if n.Op == token.ARROW {
				return ""
			}
		case *ast.CallExpr:
			switch f := ast.Unparen(n.Fun).(type) {
			case *ast.Ident:
				if p.Local(f) || p.Functions[model.Key{Name: f.Name}] != nil {
					return ""
				}
				if p.IsConversion(f.Name) {
					continue
				}
				switch f.Name {
				case "len", "min", "max":
					p.Reject(f, "ambiguous constant array length")
				}
			case *ast.ArrayType, *ast.MapType:
				continue
			}
			return ""
		}
	}
	length, _, _ := strings.Cut(kind[1:], "]")
	return length
}
