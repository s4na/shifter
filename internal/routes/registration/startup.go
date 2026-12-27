package registration

import (
	"go/ast"
	"go/token"
	"go/types"
)

// A built-in panic in main before setup aborts startup. It cannot produce a
// partially registered running server. Limit the exemption to direct error
// checks, before any registration, deferred recovery or concurrent work.
func (g *walker) startupGuards(fn *ast.FuncDecl) map[*ast.CallExpr]bool {
	info := g.plan.info
	obj := info.Defs[fn.Name]
	if fn.Name.Name != "main" || fn.Recv != nil || obj == nil || obj.Pkg() == nil ||
		obj.Pkg().Name() != "main" || fn.Type.Params.NumFields() != 0 || fn.Type.Results != nil {
		return nil
	}
	for _, used := range info.Uses {
		if used == obj {
			return nil
		}
	}
	guards := map[*ast.CallExpr]bool{}
	for _, stmt := range fn.Body.List {
		stop := false
		ast.Inspect(stmt, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.GoStmt, *ast.DeferStmt:
				stop = true
			case *ast.CallExpr:
				stop = stop || g.plan.graph.Reaches(n)
			}
			return !stop
		})
		if stop {
			break
		}
		if test, ok := stmt.(*ast.IfStmt); ok {
			if call := fatalCheck(info, test); call != nil {
				guards[call] = true
			}
		}
	}
	return guards
}

func fatalCheck(info *types.Info, test *ast.IfStmt) *ast.CallExpr {
	cond, ok := ast.Unparen(test.Cond).(*ast.BinaryExpr)
	if !ok || cond.Op != token.NEQ || test.Else != nil || len(test.Body.List) != 1 {
		return nil
	}
	lhs, _ := ast.Unparen(cond.X).(*ast.Ident)
	rhs, _ := ast.Unparen(cond.Y).(*ast.Ident)
	if lhs == nil || info.Uses[lhs] == nil || rhs == nil || info.Uses[rhs] != types.Universe.Lookup("nil") {
		return nil
	}
	stmt, ok := test.Body.List[0].(*ast.ExprStmt)
	if !ok {
		return nil
	}
	call, ok := ast.Unparen(stmt.X).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || call.Ellipsis.IsValid() {
		return nil
	}
	fun, _ := ast.Unparen(call.Fun).(*ast.Ident)
	arg, _ := ast.Unparen(call.Args[0]).(*ast.Ident)
	if fun == nil || info.Uses[fun] != types.Universe.Lookup("panic") || arg == nil || info.Uses[arg] != info.Uses[lhs] {
		return nil
	}
	return call
}
