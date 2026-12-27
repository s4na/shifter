package gohandler

import (
	"go/ast"
	"go/types"
)

// LocalCleanup accepts a no-argument method on a local variable or a local
// function taking one such variable. It checks the call shape only. The
// hook must bind the value now and provide the cleanup to run on exit.
func (p *Package) LocalCleanup(body *ast.BlockStmt, call *ast.CallExpr) bool {
	var value ast.Expr
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		if len(call.Args) != 1 || call.Ellipsis.IsValid() || p.Function(f) == nil {
			return false
		}
		value = call.Args[0]
	case *ast.SelectorExpr:
		if len(call.Args) != 0 {
			return false
		}
		value = f.X
	default:
		return false
	}
	id, ok := ast.Unparen(value).(*ast.Ident)
	if !ok {
		return false
	}
	variable, ok := p.Info.Uses[id].(*types.Var)
	return ok && variable.Pos() > body.Pos() && variable.Pos() < call.Pos()
}
