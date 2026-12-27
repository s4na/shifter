package flows

import (
	"go/ast"
	"go/types"
)

type Guard struct {
	Declaration string `json:"declaration"`
	Receiver    string `json:"receiver,omitempty"`
}

// A declaration can share an implementation, never a decision. The Ruby
// caller still has to supply a policy for each exact route binding.
func (b *builder) guard(x ast.Expr) *Guard {
	call, ok := ast.Unparen(x).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || call.Ellipsis.IsValid() {
		return nil
	}
	fn := b.Function(call.Fun)
	if fn == nil || fn.Body == nil || fn.Type.TypeParams != nil || fn.Type.Results == nil {
		return nil
	}
	params, results := fn.Type.Params.List, fn.Type.Results.List
	if len(params) != 1 || len(params[0].Names) > 1 || len(results) != 1 || len(results[0].Names) > 1 || !b.handlerResult(results[0].Type) {
		return nil
	}
	if _, variadic := params[0].Type.(*ast.Ellipsis); variadic {
		return nil
	}
	decl := b.at(fn.Pos())
	if fn.Recv == nil {
		if _, plain := ast.Unparen(call.Fun).(*ast.Ident); plain {
			return &Guard{Declaration: decl}
		}
		return nil
	}
	wrapper, method := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	next, bound := ast.Unparen(call.Args[0]).(*ast.SelectorExpr)
	if !method || !bound || len(fn.Recv.List) != 1 {
		return nil
	}
	obj, ok := b.Object(wrapper.X).(*types.Var)
	if !ok || !b.Same(next.X, obj) || obj.Pkg() == nil || obj.Parent() == obj.Pkg().Scope() {
		return nil
	}
	typ := b.Info.TypeOf(fn.Recv.List[0].Type)
	if typ == nil || !types.Identical(typ, obj.Type()) {
		return nil
	}
	for _, file := range b.Files {
		for _, d := range file.Decls {
			owner, ok := d.(*ast.FuncDecl)
			if ok && owner.Body != nil && owner.Pos() <= call.Pos() && call.End() <= owner.End() {
				if !b.Replaced(owner.Body, obj) {
					return &Guard{Declaration: decl, Receiver: b.at(obj.Pos())}
				}
				return nil
			}
		}
	}
	return nil
}

func (b *builder) handlerResult(x ast.Expr) bool {
	if b.Symbol(x, "net/http", "HandlerFunc") {
		return true
	}
	fn, ok := ast.Unparen(x).(*ast.FuncType)
	if !ok || fn.Results != nil || len(fn.Params.List) != 2 {
		return false
	}
	params := fn.Params.List
	ptr, ok := ast.Unparen(params[1].Type).(*ast.StarExpr)
	return ok && len(params[0].Names) <= 1 && len(params[1].Names) <= 1 &&
		b.Symbol(params[0].Type, "net/http", "ResponseWriter") && b.Symbol(ptr.X, "net/http", "Request")
}
