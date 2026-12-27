package control

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/s4na/shifter/internal/routes/gohandler"
)

// Match both alternatives as a unit. The host decides which channel
// operation succeeds. The plan controls whether to register the release
// or return immediately, irrespective of the source order of the cases.
func acquire(p *gohandler.Package, h gohandler.Handler, choice *ast.SelectStmt) *ast.ReturnStmt {
	if len(choice.Body.List) != 2 || !p.StableMethod(h) {
		return nil
	}
	var cancel *ast.ReturnStmt
	var release bool
	for _, stmt := range choice.Body.List {
		clause, ok := stmt.(*ast.CommClause)
		if !ok || len(clause.Body) != 1 {
			return nil
		}
		switch comm := clause.Comm.(type) {
		case *ast.SendStmt:
			release = balanced(p, h, comm, clause.Body[0])
		case *ast.ExprStmt:
			if !cancellation(p, h, comm.X) {
				return nil
			}
			cancel, _ = clause.Body[0].(*ast.ReturnStmt)
		}
	}
	if !release || cancel == nil || len(cancel.Results) != 0 {
		return nil
	}
	return cancel
}

// A send must carry only an empty struct. Its only effect in the case
// body must be deferring a receive on the same stable channel variable.
func balanced(p *gohandler.Package, h gohandler.Handler, send *ast.SendStmt, stmt ast.Stmt) bool {
	channel, ok := p.Object(send.Chan).(*types.Var)
	if !ok || !p.Same(send.Chan, channel) || p.Replaced(h.Body, channel) {
		return false
	}
	t, ok := channel.Type().Underlying().(*types.Chan)
	if !ok || t.Dir() != types.SendRecv || !types.Identical(t.Elem(), types.NewStruct(nil, nil)) {
		return false
	}
	payload, ok := ast.Unparen(send.Value).(*ast.CompositeLit)
	if !ok || len(payload.Elts) != 0 || !types.Identical(p.Info.TypeOf(payload), t.Elem()) {
		return false
	}
	deferStmt, ok := stmt.(*ast.DeferStmt)
	if !ok || len(deferStmt.Call.Args) != 0 || deferStmt.Call.Ellipsis.IsValid() {
		return false
	}
	fn, ok := ast.Unparen(deferStmt.Call.Fun).(*ast.FuncLit)
	if !ok || fn.Type.Params.NumFields() != 0 || fn.Type.Results.NumFields() != 0 || len(fn.Body.List) != 1 {
		return false
	}
	receive, ok := fn.Body.List[0].(*ast.ExprStmt)
	if !ok {
		return false
	}
	x, ok := ast.Unparen(receive.X).(*ast.UnaryExpr)
	return ok && x.Op == token.ARROW && p.Same(x.X, channel)
}

func cancellation(p *gohandler.Package, h gohandler.Handler, expr ast.Expr) bool {
	recv, ok := ast.Unparen(expr).(*ast.UnaryExpr)
	if !ok || recv.Op != token.ARROW {
		return false
	}
	x := recv.X
	for _, method := range []string{"Done", "Context"} {
		call, ok := ast.Unparen(x).(*ast.CallExpr)
		if !ok || len(call.Args) != 0 || call.Ellipsis.IsValid() {
			return false
		}
		sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != method {
			return false
		}
		x = sel.X
	}
	return p.Same(x, h.Request)
}
