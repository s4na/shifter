package control

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/s4na/shifter/internal/routes/gohandler"
)

// Only identify a loop boundary. The query, its arguments and the result
// of each Next call still require explicit bindings in the host.
func cursor(p *gohandler.Package, h gohandler.Handler, loop *ast.ForStmt) bool {
	if loop.Init != nil || loop.Post != nil || loop.Cond == nil || len(loop.Body.List) == 0 {
		return false
	}
	next, ok := ast.Unparen(loop.Cond).(*ast.CallExpr)
	if !ok || len(next.Args) != 0 || next.Ellipsis.IsValid() {
		return false
	}
	sel, ok := ast.Unparen(next.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Next" {
		return false
	}
	rows, ok := p.Object(sel.X).(*types.Var)
	if !ok || !p.Same(sel.X, rows) || rows.Pos() <= h.Body.Pos() || rows.Pos() >= loop.Pos() {
		return false
	}
	return nextMethod(p, sel, rows) && boundCursor(p, h.Body, rows, next)
}

func nextMethod(p *gohandler.Package, sel *ast.SelectorExpr, rows *types.Var) bool {
	method := p.Object(sel)
	if method == nil {
		// Static package discovery leaves imported types unresolved.
		t := rows.Type().Underlying()
		if ptr, ok := t.(*types.Pointer); ok {
			t = ptr.Elem().Underlying()
		}
		return t == types.Typ[types.Invalid]
	}
	fn, ok := method.(*types.Func)
	if !ok {
		return false
	}
	sig := fn.Signature()
	return sig.Recv() != nil && sig.Params().Len() == 0 && sig.Results().Len() == 1 &&
		types.Identical(sig.Results().At(0).Type(), types.Typ[types.Bool])
}

// Require a fresh first result and direct method calls on that exact
// variable. A reassignment, alias, address or second Next could change
// which cursor is advanced or consume a row outside the generated loop.
func boundCursor(p *gohandler.Package, body *ast.BlockStmt, rows *types.Var, next *ast.CallExpr) bool {
	allowed := map[*ast.Ident]bool{}
	bound, stable := false, true
	ast.Inspect(body, func(n ast.Node) bool {
		if !stable {
			return false
		}
		switch x := n.(type) {
		case *ast.AssignStmt:
			if x.Tok != token.DEFINE || len(x.Lhs) != 2 || len(x.Rhs) != 1 {
				break
			}
			if id, ok := x.Lhs[0].(*ast.Ident); ok && p.Info.Defs[id] == rows {
				second, named := x.Lhs[1].(*ast.Ident)
				bound = named && second.Name != id.Name && query(p, x.Rhs[0])
			}
		case *ast.CallExpr:
			sel, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr)
			if ok && (sel.Sel.Name != "Next" || x == next) {
				if id, ok := ast.Unparen(sel.X).(*ast.Ident); ok && p.Same(id, rows) {
					allowed[id] = true
				}
			}
		case *ast.Ident:
			stable = p.Info.Uses[x] != rows || allowed[x]
		}
		return stable
	})
	return bound && stable
}

func query(p *gohandler.Package, expr ast.Expr) bool {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Query" && sel.Sel.Name != "QueryContext" {
		return false
	}
	if p.Info.Types[sel.X].IsType() {
		return false
	}
	if obj := p.Object(sel); obj != nil {
		fn, ok := obj.(*types.Func)
		return ok && fn.Signature().Results().Len() == 2
	}
	return true
}
