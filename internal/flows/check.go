package flows

import (
	"go/ast"
	"go/token"
	"go/types"
)

// Check marks an exact if !check(w, input) { return }. The original two
// hooks remain available. Only an explicit implementation may join them.
type Check struct {
	Parameter   string `json:"parameter,omitempty"`
	Declaration string `json:"declaration"`
	Finish      string `json:"finish"`
}

func (b *builder) check(stmt *ast.IfStmt, branch Step) {
	if branch.Op != "predicate" || stmt.Init != nil || stmt.Else != nil || len(stmt.Body.List) != 1 ||
		len(branch.Then) != 1 || branch.Then[0].Op != "finish" {
		return
	}
	if _, ok := stmt.Body.List[0].(*ast.ReturnStmt); !ok {
		return
	}
	test, ok := ast.Unparen(stmt.Cond).(*ast.UnaryExpr)
	if !ok || test.Op != token.NOT {
		return
	}
	call, ok := ast.Unparen(test.X).(*ast.CallExpr)
	if !ok || call.Ellipsis.IsValid() || len(call.Args) != 2 || !b.Same(call.Args[0], b.h.Writer) {
		return
	}
	fn := b.Function(call.Fun)
	if fn == nil || fn.Body == nil || fn.Type.TypeParams != nil || fn.Type.Results == nil || !b.sameReceiver(fn, call.Fun) {
		return
	}
	params, results := fn.Type.Params.List, fn.Type.Results.List
	if len(params) != 2 || len(params[0].Names) > 1 || len(params[1].Names) > 1 ||
		len(results) != 1 || len(results[0].Names) > 1 || !b.Same(results[0].Type, types.Universe.Lookup("bool")) {
		return
	}
	if !b.Symbol(params[0].Type, "net/http", "ResponseWriter") {
		return
	}
	var parameter string
	if b.Same(call.Args[1], b.h.Request) {
		req, ok := ast.Unparen(params[1].Type).(*ast.StarExpr)
		if !ok || !b.Symbol(req.X, "net/http", "Request") || b.Replaced(b.h.Body, b.h.Request) {
			return
		}
	} else if b.ExtraArgument(b.h, call.Args[1], params[1].Type) {
		parameter = b.at(b.h.Extra.Pos())
	} else {
		return
	}
	for i := range b.flow.Hooks {
		h := &b.flow.Hooks[i]
		if h.Key == branch.Key {
			b.automatic++
			h.Check = &Check{Parameter: parameter, Declaration: b.at(fn.Pos()), Finish: branch.Then[0].Key}
			return
		}
	}
}
