package factory

import (
	"fmt"
	"go/ast"
	"go/token"
)

// Only construct a mux and bind pure closures. Replaying a function with
// side effects or mutable captured locals on each request changes behavior.
func construction(files []*ast.File, fn *ast.FuncDecl, calls []*ast.CallExpr) error {
	main := fn.Recv == nil && fn.Name.Name == "main"
	body := fn.Body.List
	if !main && len(body) != len(calls)+2 || main && len(body) != len(calls)+1 && len(body) != len(calls)+2 {
		return fmt.Errorf("expected only ServeMux creation, registration and handoff")
	}
	receiver := "http"
	if len(body) == len(calls)+2 {
		decl, ok := body[0].(*ast.AssignStmt)
		if !ok || decl.Tok != token.DEFINE || len(decl.Lhs) != 1 || len(decl.Rhs) != 1 {
			return fmt.Errorf("expected a local ServeMux")
		}
		id, ok := decl.Lhs[0].(*ast.Ident)
		if !ok || !packageCall(decl.Rhs[0], "http", "NewServeMux", 0) {
			return fmt.Errorf("expected http.NewServeMux")
		}
		receiver = id.Name
	}
	if main && !listen(body[len(body)-1], receiver) {
		return fmt.Errorf("expected direct handoff to http.ListenAndServe")
	}
	for _, call := range calls {
		sel := call.Fun.(*ast.SelectorExpr)
		id, ok := sel.X.(*ast.Ident)
		if !ok || id.Name != receiver || len(call.Args) != 2 || !handler(files, fn, call.Args[1]) {
			return fmt.Errorf("expected a direct handler or a wrapper returning a closure")
		}
	}
	return nil
}

func packageCall(expr ast.Expr, pkg, name string, count int) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != count {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == pkg
}
func listen(stmt ast.Stmt, receiver string) bool {
	expr, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return false
	}
	e := expr.X
	if packageCall(e, "log", "Fatal", 1) {
		e = e.(*ast.CallExpr).Args[0]
	}
	if !packageCall(e, "http", "ListenAndServe", 2) {
		return false
	}
	args := e.(*ast.CallExpr).Args
	_, literal := args[0].(*ast.BasicLit)
	id, ok := args[1].(*ast.Ident)
	if receiver == "http" {
		receiver = "nil"
	}
	return literal && ok && id.Name == receiver
}

func handler(files []*ast.File, factory *ast.FuncDecl, e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident, *ast.FuncLit:
		return true
	case *ast.SelectorExpr:
		_, ok := x.X.(*ast.Ident)
		return ok
	case *ast.CallExpr:
		for _, a := range x.Args {
			switch a := a.(type) {
			case *ast.BasicLit, *ast.Ident:
				continue
			case *ast.SelectorExpr:
				if _, ok := a.X.(*ast.Ident); ok {
					continue
				}
			}
			return false
		}
		name := ""
		owner := ""
		switch target := x.Fun.(type) {
		case *ast.Ident:
			name = target.Name
		case *ast.SelectorExpr:
			id, ok := target.X.(*ast.Ident)
			if !ok || factory.Recv == nil || len(factory.Recv.List[0].Names) != 1 || factory.Recv.List[0].Names[0].Name != id.Name {
				return false
			}
			name = target.Sel.Name
			owner = receiverName(factory)
		default:
			return false
		}
		for _, file := range files {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Name.Name != name || receiverName(fn) != owner {
					continue
				}
				if fn.Body == nil || len(fn.Body.List) != 1 {
					return false
				}
				ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
				if !ok || len(ret.Results) != 1 {
					return false
				}
				closure, ok := ret.Results[0].(*ast.FuncLit)
				return ok && immutableCaptures(fn, closure)
			}
		}
	}
	return false
}

func receiverName(fn *ast.FuncDecl) string {
	if fn.Recv == nil {
		return ""
	}
	typ := fn.Recv.List[0].Type
	if ptr, ok := typ.(*ast.StarExpr); ok {
		typ = ptr.X
	}
	if id, ok := typ.(*ast.Ident); ok {
		return id.Name
	}
	return "?"
}

// Refuse a wrapper which mutates its captured parameters, even when the
// closure is the only expression in its return statement.
func immutableCaptures(fn *ast.FuncDecl, closure *ast.FuncLit) bool {
	args := map[string]bool{}
	for _, field := range fn.Type.Params.List {
		for _, id := range field.Names {
			args[id.Name] = true
		}
	}
	ok := true
	ast.Inspect(closure.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, lhs := range x.Lhs {
				if id, found := lhs.(*ast.Ident); found && args[id.Name] {
					ok = false
				}
			}
		case *ast.IncDecStmt:
			if id, found := x.X.(*ast.Ident); found && args[id.Name] {
				ok = false
			}
		}
		return ok
	})
	return ok
}
