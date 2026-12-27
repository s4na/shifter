package factory

import (
	"go/ast"
	"go/token"
	"go/types"
)

// A middleware constructor runs once in Go, but once per request here.
// Only compose constructors whose entire body returns a closure.
func (idx *index) handler(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident, *ast.FuncLit:
		return true
	case *ast.SelectorExpr:
		_, ok := x.X.(*ast.Ident)
		return ok
	case *ast.CallExpr:
		if idx.symbol(x.Fun, "net/http", "HandlerFunc") {
			return len(x.Args) == 1 && idx.handler(x.Args[0])
		}
		fn := idx.localFunction(x)
		if fn == nil || len(fn.Body.List) != 1 || fn.Type.Params.NumFields() != len(x.Args) {
			return false
		}
		// A closure may read its own named result. Go assigns it before
		// handing the function to the caller, which the Ruby return bypasses.
		if fn.Type.Results.NumFields() != 1 || len(fn.Type.Results.List[0].Names) != 0 {
			return false
		}
		for _, arg := range x.Args {
			if !idx.handler(arg) {
				return false
			}
		}
		ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 1 {
			return false
		}
		result := ast.Unparen(ret.Results[0])
		if cast, ok := result.(*ast.CallExpr); ok && len(cast.Args) == 1 && idx.symbol(cast.Fun, "net/http", "HandlerFunc") {
			result = ast.Unparen(cast.Args[0])
		}
		closure, ok := result.(*ast.FuncLit)
		return ok && idx.immutableCaptures(fn, closure)
	}
	return false
}

// Refuse a wrapper which mutates its captured parameters, even when the
// closure is the only expression in its return statement.
func (idx *index) immutableCaptures(fn *ast.FuncDecl, closure *ast.FuncLit) bool {
	args := map[types.Object]bool{}
	for _, fields := range []*ast.FieldList{fn.Recv, fn.Type.Params} {
		if fields == nil {
			continue
		}
		for _, field := range fields.List {
			for _, id := range field.Names {
				if obj := idx.info.Defs[id]; obj != nil {
					args[obj] = true
				}
			}
		}
	}
	captured := func(e ast.Expr) bool {
		for e != nil {
			switch v := ast.Unparen(e).(type) {
			case *ast.SelectorExpr:
				e = v.X
			case *ast.IndexExpr:
				e = v.X
			case *ast.StarExpr:
				e = v.X
			default:
				return args[idx.object(e)]
			}
		}
		return false
	}
	for node := range ast.Preorder(closure.Body) {
		switch x := node.(type) {
		case *ast.SelectorExpr:
			// Both a method call and a saved method value can implicitly
			// take the captured address. Check the declaring receiver so
			// methods promoted through an embedded field count too.
			if method, ok := idx.info.Uses[x.Sel].(*types.Func); ok && captured(x.X) {
				if recv := method.Signature().Recv(); recv != nil {
					if _, pointer := types.Unalias(recv.Type()).(*types.Pointer); pointer {
						return false
					}
				}
			}
		case *ast.AssignStmt:
			for _, lhs := range x.Lhs {
				if captured(lhs) {
					return false
				}
			}
		case *ast.IncDecStmt:
			if captured(x.X) {
				return false
			}
		case *ast.UnaryExpr:
			if x.Op == token.AND && captured(x.X) {
				return false
			}
		case *ast.RangeStmt:
			if captured(x.Key) || captured(x.Value) {
				return false
			}
		}
	}
	return true
}
