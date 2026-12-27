package flows

import (
	"go/ast"
	"go/types"
)

// The only work in the non-nil branch must be one local call with the
// original writer and the exact value just tested, followed by return.
// Never infer the status, message or side effects of the function itself.
func (b *builder) responder(stmt *ast.IfStmt, test Step) {
	if test.Op != "nil" {
		return
	}
	body, steps := stmt.Body, test.Then
	if !test.Not {
		body, _ = stmt.Else.(*ast.BlockStmt)
		steps = test.Else
	}
	if body == nil || len(body.List) != 2 || len(steps) != 1 || steps[0].Op != "finish" {
		return
	}
	if _, ok := body.List[1].(*ast.ReturnStmt); !ok {
		return
	}
	expr, ok := body.List[0].(*ast.ExprStmt)
	if !ok {
		return
	}
	call, ok := ast.Unparen(expr.X).(*ast.CallExpr)
	if !ok || len(call.Args) != 2 || call.Ellipsis.IsValid() || !b.Same(call.Args[0], b.h.Writer) {
		return
	}
	value, ok := ast.Unparen(call.Args[1]).(*ast.Ident)
	if !ok || value.Name != test.Result || !b.compared(stmt.Cond, b.Info.Uses[value]) {
		return
	}
	fn := b.Function(call.Fun)
	if !b.errorFunction(fn, call.Fun) {
		return
	}
	for i := range b.flow.Hooks {
		hook := &b.flow.Hooks[i]
		if hook.Key == steps[0].Key {
			hook.Responder = b.at(fn.Pos())
			return
		}
	}
}

func (b *builder) compared(cond ast.Expr, object types.Object) bool {
	x := ast.Unparen(cond)
	if unary, ok := x.(*ast.UnaryExpr); ok {
		x = ast.Unparen(unary.X)
	}
	cmp, ok := x.(*ast.BinaryExpr)
	return ok && (b.Same(cmp.X, object) || b.Same(cmp.Y, object))
}

// Restrict methods to the handler's own unmodified receiver. Matching a
// declaration alone would lose the choice of a different service object.
func (b *builder) errorFunction(fn *ast.FuncDecl, fun ast.Expr) bool {
	if fn == nil || fn.Body == nil || fn.Type.Results != nil || fn.Type.TypeParams != nil {
		return false
	}
	args := fn.Type.Params.List
	if len(args) != 2 || len(args[0].Names) > 1 || len(args[1].Names) > 1 ||
		!b.Symbol(args[0].Type, "net/http", "ResponseWriter") || !b.Same(args[1].Type, types.Universe.Lookup("error")) {
		return false
	}
	return b.sameReceiver(fn, fun)
}

func (b *builder) sameReceiver(fn *ast.FuncDecl, fun ast.Expr) bool {
	if fn.Recv == nil {
		_, plain := ast.Unparen(fun).(*ast.Ident)
		return plain
	}
	sel, ok := ast.Unparen(fun).(*ast.SelectorExpr)
	r := b.h.Receiver
	if !ok || !b.Same(sel.X, r) || len(fn.Recv.List) != 1 || b.Replaced(b.h.Body, r) {
		return false
	}
	typ := b.Info.TypeOf(fn.Recv.List[0].Type)
	return typ != nil && types.Identical(typ, r.Type())
}
