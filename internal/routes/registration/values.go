package registration

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strings"
)

// Match receiver identities across helper calls. Different instances must not
// silently turn into a single route table.
func (g *walker) receiver(x ast.Expr) string {
	switch e := ast.Unparen(x).(type) {
	case *ast.Ident:
		obj := g.plan.info.Uses[e]
		if g.plan.graph.Written(obj) {
			return ""
		}
		if name, ok := g.receivers[obj]; ok {
			return name
		}
		if pkg, ok := obj.(*types.PkgName); ok {
			return pkg.Imported().Path()
		}
		if obj != nil {
			return fmt.Sprintf("%d", obj.Pos())
		}
		return e.Name
	case *ast.SelectorExpr:
		if g.plan.graph.FieldWritten(e.Sel.Name) {
			return ""
		}
		if prefix := g.receiver(e.X); prefix != "" {
			return prefix + "." + e.Sel.Name
		}
	}
	return ""
}

type bindings map[types.Object]string

// Constant recognizes literal strings and standard net/http method constants
// in a table initializer, where no runtime bindings are available.
func Constant(info *types.Info, x ast.Expr) (string, bool) {
	return literal(info, x, nil)
}

func literal(info *types.Info, x ast.Expr, env bindings) (string, bool) {
	if v := info.Types[x].Value; v != nil && v.Kind() == constant.String {
		return constant.StringVal(v), true
	}
	switch e := ast.Unparen(x).(type) {
	case *ast.Ident:
		s, ok := env[info.Uses[e]]
		return s, ok
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok {
			if pkg, ok := info.Uses[id].(*types.PkgName); ok && pkg.Imported().Path() == "net/http" {
				switch e.Sel.Name {
				case "MethodGet", "MethodHead", "MethodPost", "MethodPut", "MethodPatch", "MethodDelete", "MethodOptions":
					return strings.ToUpper(strings.TrimPrefix(e.Sel.Name, "Method")), true
				}
			}
		}
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			a, ok := literal(info, e.X, env)
			b, ok2 := literal(info, e.Y, env)
			if ok && ok2 && len(a)+len(b) <= 8192 {
				return a + b, true
			}
		}
	}
	return "", false
}
