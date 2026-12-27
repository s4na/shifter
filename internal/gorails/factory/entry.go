package factory

import (
	"go/ast"
	"go/token"
)

// A bootstrap can wrap an otherwise supported mux in authentication or
// other middleware. Require evidence that the selected handler is the
// factory's direct return value whenever a separate main is present.
func directEntry(main *ast.FuncDecl, e Entry) bool {
	if main == nil || (e.Name == "main" && e.Owner == "") {
		return true
	}
	match := func(expr ast.Expr) bool {
		call, ok := expr.(*ast.CallExpr)
		if !ok || len(call.Args) != 0 {
			return false
		}
		if name, ok := call.Fun.(*ast.Ident); ok {
			return e.Owner == "" && name.Name == e.Name
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		return ok && e.Owner != "" && sel.Sel.Name == e.Name
	}
	servers := map[string]bool{}
	var listeners int
	valid := true
	ast.Inspect(main.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			if len(x.Lhs) != 1 || len(x.Rhs) != 1 {
				return true
			}
			id, ok := x.Lhs[0].(*ast.Ident)
			if !ok {
				return true
			}
			if servers[id.Name] {
				valid = false
			}
			obj, ok := x.Rhs[0].(*ast.CompositeLit)
			if !ok || x.Tok != token.DEFINE {
				return true
			}
			typ, ok := obj.Type.(*ast.SelectorExpr)
			if !ok || typ.Sel.Name != "Server" {
				return true
			}
			for _, pair := range obj.Elts {
				kv, ok := pair.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := kv.Key.(*ast.Ident)
				if ok && key.Name == "Handler" && match(kv.Value) {
					servers[id.Name] = true
				}
			}
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			switch sel.Sel.Name {
			case "ListenAndServe":
				listeners++
				id, ok := sel.X.(*ast.Ident)
				if !ok || !(id.Name == "http" && len(x.Args) == 2 && match(x.Args[1]) || servers[id.Name] && len(x.Args) == 0) {
					valid = false
				}
			case "Serve", "ServeTLS", "ListenAndServeTLS":
				valid = false
			}
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok && servers[id.Name] && x.Sel.Name != "ListenAndServe" {
				valid = false
			}
		}
		return valid
	})
	return valid && listeners == 1
}
