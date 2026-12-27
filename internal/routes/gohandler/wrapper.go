package gohandler

import (
	"go/ast"
	"go/token"
	"go/types"
)

// A declaration can share an implementation, never a decision. The Ruby
// caller still has to supply a policy for each exact route binding.
func (b *Package) WrapperIdentity(x ast.Expr) (declaration, receiver token.Pos) {
	call, ok := ast.Unparen(x).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || call.Ellipsis.IsValid() {
		return token.NoPos, token.NoPos
	}
	fn := b.Function(call.Fun)
	if fn == nil || fn.Body == nil || fn.Type.TypeParams != nil || fn.Type.Results == nil {
		return token.NoPos, token.NoPos
	}
	params, results := fn.Type.Params.List, fn.Type.Results.List
	if len(params) != 1 || len(params[0].Names) > 1 || len(results) != 1 || len(results[0].Names) > 1 || !b.handlerResult(results[0].Type) {
		return token.NoPos, token.NoPos
	}
	if _, variadic := params[0].Type.(*ast.Ellipsis); variadic {
		return token.NoPos, token.NoPos
	}
	decl := fn.Pos()
	if fn.Recv == nil {
		if _, plain := ast.Unparen(call.Fun).(*ast.Ident); plain {
			return decl, token.NoPos
		}
		return token.NoPos, token.NoPos
	}
	wrapper, method := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	next, bound := ast.Unparen(call.Args[0]).(*ast.SelectorExpr)
	if !method || !bound || len(fn.Recv.List) != 1 {
		return token.NoPos, token.NoPos
	}
	obj, ok := b.Object(wrapper.X).(*types.Var)
	if !ok || !b.Same(next.X, obj) || obj.Pkg() == nil || obj.Parent() == obj.Pkg().Scope() {
		return token.NoPos, token.NoPos
	}
	typ := b.Info.TypeOf(fn.Recv.List[0].Type)
	if typ == nil || !types.Identical(typ, obj.Type()) {
		return token.NoPos, token.NoPos
	}
	for _, file := range b.Files {
		for _, d := range file.Decls {
			owner, ok := d.(*ast.FuncDecl)
			if ok && owner.Body != nil && owner.Pos() <= call.Pos() && call.End() <= owner.End() {
				if !b.Replaced(owner.Body, obj) {
					return decl, obj.Pos()
				}
				return token.NoPos, token.NoPos
			}
		}
	}
	return token.NoPos, token.NoPos
}

func (b *Package) handlerResult(x ast.Expr) bool {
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
