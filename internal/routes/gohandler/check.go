package gohandler

import (
	"go/ast"
	"go/token"
	"go/types"
)

// EarlyReturn matches if !check(w, input) { return } and identifies the
// input by the third parameter's position, or NoPos for the request.
// Callers must still implement the check and any refusal it produces.
func (p *Package) EarlyReturn(h Handler, stmt *ast.IfStmt) (*ast.FuncDecl, token.Pos) {
	if stmt.Init != nil || stmt.Else != nil || len(stmt.Body.List) != 1 {
		return nil, token.NoPos
	}
	if ret, ok := stmt.Body.List[0].(*ast.ReturnStmt); !ok || len(ret.Results) != 0 {
		return nil, token.NoPos
	}
	test, ok := ast.Unparen(stmt.Cond).(*ast.UnaryExpr)
	if !ok || test.Op != token.NOT {
		return nil, token.NoPos
	}
	call, ok := ast.Unparen(test.X).(*ast.CallExpr)
	if !ok || call.Ellipsis.IsValid() || len(call.Args) != 2 || !p.Same(call.Args[0], h.Writer) {
		return nil, token.NoPos
	}
	fn := p.Function(call.Fun)
	if fn == nil || fn.Body == nil || fn.Type.TypeParams != nil || fn.Type.Results == nil || !p.SameReceiver(h, fn, call.Fun) {
		return nil, token.NoPos
	}
	params, results := fn.Type.Params.List, fn.Type.Results.List
	if len(params) != 2 || len(params[0].Names) > 1 || len(params[1].Names) > 1 ||
		len(results) != 1 || len(results[0].Names) > 1 || !p.Same(results[0].Type, types.Universe.Lookup("bool")) {
		return nil, token.NoPos
	}
	if !p.Symbol(params[0].Type, "net/http", "ResponseWriter") {
		return nil, token.NoPos
	}
	var parameter token.Pos
	if p.Same(call.Args[1], h.Request) {
		req, ok := ast.Unparen(params[1].Type).(*ast.StarExpr)
		if !ok || !p.Symbol(req.X, "net/http", "Request") || p.Replaced(h.Body, h.Request) {
			return nil, token.NoPos
		}
	} else if p.ExtraArgument(h, call.Args[1], params[1].Type) {
		parameter = h.Extra.Pos()
	} else {
		return nil, token.NoPos
	}
	return fn, parameter
}

// SameReceiver accepts a local function or the handler's own method.
// The same declaration on a different service can have different effects.
func (p *Package) SameReceiver(h Handler, fn *ast.FuncDecl, fun ast.Expr) bool {
	if fn.Recv == nil {
		_, plain := ast.Unparen(fun).(*ast.Ident)
		return plain
	}
	sel, ok := ast.Unparen(fun).(*ast.SelectorExpr)
	r := h.Receiver
	if !ok || !p.Same(sel.X, r) || len(fn.Recv.List) != 1 || p.Replaced(h.Body, r) {
		return false
	}
	typ := p.Info.TypeOf(fn.Recv.List[0].Type)
	return typ != nil && types.Identical(typ, r.Type())
}
