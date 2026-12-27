package goinput

import (
	"go/ast"
	"go/types"
)

// dbArgs accepts only a known *sql.DB and, for a context call, the incoming request's context.
func (u *goUnit) dbArgs(c *ast.CallExpr, r types.Object, method string) []ast.Expr {
	if c == nil {
		return nil
	}
	sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	db := u.object(sel.X)
	if field, ok := ast.Unparen(sel.X).(*ast.SelectorExpr); ok {
		if u.object(field.X) == nil {
			return nil
		}
		db = u.info.Uses[field.Sel]
	}
	if !u.db[db] {
		return nil
	}
	args := c.Args
	if sel.Sel.Name == method+"Context" && len(args) > 0 && u.method(goCall(args[0], 0), r, "Context") {
		args = args[1:]
	} else if sel.Sel.Name != method {
		return nil
	}
	if len(args) == 0 {
		return nil
	}
	return args
}
