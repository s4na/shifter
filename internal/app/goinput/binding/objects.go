package binding

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"unicode/utf8"
)

func (u *Package) Object(e ast.Expr) types.Object {
	if e == nil {
		return nil
	}
	id, _ := ast.Unparen(e).(*ast.Ident)
	if id == nil {
		return nil
	}
	return u.Info.ObjectOf(id)
}

func (u *Package) Same(e ast.Expr, obj types.Object) bool {
	return obj != nil && u.Object(e) == obj
}

func (u *Package) Imported(e ast.Expr, path string) bool {
	p, ok := u.Object(e).(*types.PkgName)
	return ok && p.Imported().Path() == path
}

func (u *Package) Symbol(e ast.Expr, path, name string) bool {
	s, ok := ast.Unparen(e).(*ast.SelectorExpr)
	return ok && s.Sel.Name == name && u.Imported(s.X, path)
}

func (u *Package) Pointer(e ast.Expr, path, name string) bool {
	star, ok := ast.Unparen(e).(*ast.StarExpr)
	return ok && u.Symbol(star.X, path, name)
}

func (u *Package) String(e ast.Expr) (string, bool) {
	v := u.Info.Types[e].Value
	if v == nil || v.Kind() != constant.String {
		return "", false
	}
	s := constant.StringVal(v)
	return s, utf8.ValidString(s)
}

// Match a direct call with exactly n arguments. A negative n means a
// variable argument count, never a dynamic slice expansion.
func Call(e ast.Expr, n int) *ast.CallExpr {
	c, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || c.Ellipsis.IsValid() || n >= 0 && len(c.Args) != n {
		return nil
	}
	return c
}

func Statement(s ast.Stmt, n int) *ast.CallExpr {
	expr, ok := s.(*ast.ExprStmt)
	if !ok {
		return nil
	}
	return Call(expr.X, n)
}

func Assign(s ast.Stmt, tok token.Token, count int) *ast.AssignStmt {
	a, ok := s.(*ast.AssignStmt)
	if !ok || a.Tok != tok || len(a.Lhs) != count || len(a.Rhs) != 1 {
		return nil
	}
	return a
}

func (u *Package) Method(c *ast.CallExpr, obj types.Object, name string) bool {
	if c == nil {
		return false
	}
	sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	return ok && sel.Sel.Name == name && u.Same(sel.X, obj)
}

func (u *Package) Params(t *ast.FuncType, kinds ...string) []types.Object {
	if t == nil || t.Results != nil || t.TypeParams != nil || len(t.Params.List) != len(kinds) {
		return nil
	}
	args := make([]types.Object, len(kinds))
	for i, kind := range kinds {
		field := t.Params.List[i]
		switch kind {
		case "writer":
			if !u.Symbol(field.Type, "net/http", "ResponseWriter") {
				return nil
			}
		case "request":
			if !u.Pointer(field.Type, "net/http", "Request") {
				return nil
			}
		case "rows":
			if !u.Pointer(field.Type, "database/sql", "Rows") {
				return nil
			}
		case "any", "error", "int":
			if iface, ok := ast.Unparen(field.Type).(*ast.InterfaceType); kind == "any" && ok && len(iface.Methods.List) == 0 {
				break
			}
			if !u.Same(field.Type, types.Universe.Lookup(kind)) {
				return nil
			}
		default:
			return nil
		}
		if len(field.Names) == 0 {
			continue
		}
		if len(field.Names) != 1 {
			return nil
		}
		args[i] = u.Info.Defs[field.Names[0]]
	}
	return args
}

func (u *Package) ErrorTest(e ast.Expr, err types.Object) bool {
	test, ok := ast.Unparen(e).(*ast.BinaryExpr)
	return ok && test.Op == token.NEQ && u.Same(test.X, err) && u.Same(test.Y, types.Universe.Lookup("nil"))
}
