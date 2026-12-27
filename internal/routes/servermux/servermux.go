// Package servermux identifies a fresh ServeMux wired directly to an HTTP server.
package servermux

import (
	"go/ast"
	"go/token"
	"go/types"
)

// Link names one specific call, not every use of the same function or method.
type Link struct {
	Statement ast.Stmt
	Call      *ast.CallExpr
	Factory   *ast.FuncDecl
}

// Find requires main to end with a direct HTTP server startup. This rules
// out wrapping, replacing or passing on the server's handler.
func Find(files []*ast.File, info *types.Info) Link {
	var main *ast.FuncDecl
	functions := map[types.Object]*ast.FuncDecl{}
	for _, file := range files {
		if file.Name.Name != "main" {
			continue
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if obj := info.Defs[fn.Name]; obj != nil {
				functions[obj] = fn
			}
			if fn.Recv == nil && fn.Name.Name == "main" {
				if main != nil {
					return Link{}
				}
				main = fn
			}
		}
	}
	if main == nil || main.Type.TypeParams != nil || main.Type.Params.NumFields() != 0 ||
		main.Type.Results != nil || info.Defs[main.Name] == nil {
		return Link{}
	}
	// A recursive or scheduled main would no longer be a single startup.
	for _, obj := range info.Uses {
		if obj == info.Defs[main.Name] {
			return Link{}
		}
	}
	s, call := startup(info, main.Body.List)
	if call == nil {
		return Link{}
	}
	var id *ast.Ident
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		if _, simple := ast.Unparen(f.X).(*ast.Ident); simple {
			id = f.Sel
		}
	}
	fn := functions[info.Uses[id]]
	if fn == nil || !fresh(info, fn) {
		return Link{}
	}
	return Link{Statement: s, Call: call, Factory: fn}
}

func define(info *types.Info, stmt ast.Stmt) (*ast.AssignStmt, types.Object) {
	a, ok := stmt.(*ast.AssignStmt)
	if !ok || a.Tok != token.DEFINE || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
		return nil, nil
	}
	id, _ := a.Lhs[0].(*ast.Ident)
	return a, info.Defs[id]
}

func symbol(info *types.Info, x ast.Expr, path, name string) bool {
	s, ok := ast.Unparen(x).(*ast.SelectorExpr)
	if !ok || s.Sel.Name != name {
		return false
	}
	id, _ := ast.Unparen(s.X).(*ast.Ident)
	p, ok := info.Uses[id].(*types.PkgName)
	return ok && p.Imported().Path() == path
}

func startup(info *types.Info, body []ast.Stmt) (ast.Stmt, *ast.CallExpr) {
	if len(body) == 0 {
		return nil, nil
	}
	last := body[len(body)-1]
	expr, ok := last.(*ast.ExprStmt)
	if !ok {
		return nil, nil
	}
	c, _ := ast.Unparen(expr.X).(*ast.CallExpr)
	if c != nil && len(c.Args) == 1 && !c.Ellipsis.IsValid() && symbol(info, c.Fun, "log", "Fatal") {
		c, _ = ast.Unparen(c.Args[0]).(*ast.CallExpr)
	}
	if c == nil || c.Ellipsis.IsValid() {
		return nil, nil
	}
	if len(c.Args) == 2 && symbol(info, c.Fun, "net/http", "ListenAndServe") && noCalls(c.Args[0]) {
		call, ok := ast.Unparen(c.Args[1]).(*ast.CallExpr)
		if ok && len(call.Args) == 0 {
			return last, call
		}
	}
	if len(body) < 2 || len(c.Args) != 0 {
		return nil, nil
	}
	s, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if !ok || s.Sel.Name != "ListenAndServe" {
		return nil, nil
	}
	a, server := define(info, body[len(body)-2])
	id, _ := ast.Unparen(s.X).(*ast.Ident)
	if server == nil || info.Uses[id] != server {
		return nil, nil
	}
	return a, handler(info, a.Rhs[0])
}

// Never hide other registration calls inside an address or timeout.
func noCalls(x ast.Expr) bool {
	for node := range ast.Preorder(x) {
		if _, nested := node.(*ast.CallExpr); nested {
			return false
		}
	}
	return true
}

func handler(info *types.Info, value ast.Expr) *ast.CallExpr {
	if addr, ok := ast.Unparen(value).(*ast.UnaryExpr); ok && addr.Op == token.AND {
		value = addr.X
	}
	lit, ok := ast.Unparen(value).(*ast.CompositeLit)
	if !ok || !symbol(info, lit.Type, "net/http", "Server") {
		return nil
	}
	var call *ast.CallExpr
	for _, el := range lit.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			return nil
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			return nil
		}
		switch key.Name {
		case "Handler":
			if call != nil {
				return nil
			}
			call, ok = ast.Unparen(kv.Value).(*ast.CallExpr)
			if !ok || len(call.Args) != 0 {
				return nil
			}
		case "Addr", "ReadTimeout", "ReadHeaderTimeout", "WriteTimeout", "IdleTimeout", "MaxHeaderBytes":
			if !noCalls(kv.Value) {
				return nil
			}
		default:
			return nil
		}
	}
	return call
}

// Each call must create its own mux. Its only uses are as a registration
// receiver and as the return value. A closure must not capture the mux.
func fresh(info *types.Info, fn *ast.FuncDecl) bool {
	body, results := fn.Body.List, fn.Type.Results
	if fn.Type.TypeParams != nil || fn.Type.Params.NumFields() != 0 ||
		results == nil || results.NumFields() != 1 || len(body) < 3 {
		return false
	}
	if t := results.List[0].Type; !symbol(info, t, "net/http", "Handler") {
		ptr, ok := ast.Unparen(t).(*ast.StarExpr)
		if !ok || !symbol(info, ptr.X, "net/http", "ServeMux") {
			return false
		}
	}
	a, mux := define(info, body[0])
	if mux == nil {
		return false
	}
	init, ok := ast.Unparen(a.Rhs[0]).(*ast.CallExpr)
	if !ok || len(init.Args) != 0 || !symbol(info, init.Fun, "net/http", "NewServeMux") {
		return false
	}
	ret, ok := body[len(body)-1].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	result, _ := ast.Unparen(ret.Results[0]).(*ast.Ident)
	if info.Uses[result] != mux {
		return false
	}
	for _, stmt := range body[1 : len(body)-1] {
		expr, ok := stmt.(*ast.ExprStmt)
		if !ok {
			return false
		}
		call, ok := ast.Unparen(expr.X).(*ast.CallExpr)
		if !ok || len(call.Args) != 2 {
			return false
		}
		sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "HandleFunc" && sel.Sel.Name != "Handle" {
			return false
		}
		id, _ := ast.Unparen(sel.X).(*ast.Ident)
		if info.Uses[id] != mux {
			return false
		}
		for _, arg := range call.Args {
			for node := range ast.Preorder(arg) {
				if ref, ok := node.(*ast.Ident); ok && info.Uses[ref] == mux {
					return false
				}
			}
		}
	}
	return true
}
