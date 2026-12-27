package factory

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"strconv"
)

// Discovery parses without object resolution. Resolve the single startup
// file locally to distinguish a same-named local function from the factory.
// Cross-file declarations have no local object.
func directEntry(source string, e Entry) bool {
	if source == "" || (e.Name == "main" && e.Owner == "") {
		return true
	}
	file, err := parser.ParseFile(token.NewFileSet(), "", source, 0)
	if err != nil {
		return false
	}
	m := file.Scope.Lookup("main")
	if m == nil {
		return false
	}
	fn, ok := m.Decl.(*ast.FuncDecl)
	if !ok || fn.Body == nil || len(fn.Body.List) == 0 {
		return false
	}
	start := bootstrap{file, e, imports(file)}
	return start.handoff(fn.Body)
}

type bootstrap struct {
	file    *ast.File
	entry   Entry
	imports map[string]string
}

func imports(file *ast.File) map[string]string {
	out := map[string]string{}
	for _, spec := range file.Imports {
		full, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		name := path.Base(full)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		out[name] = full
	}
	return out
}

func (b bootstrap) qualifier(x ast.Expr, pkg string) bool {
	id, ok := x.(*ast.Ident)
	return ok && id.Obj == nil && b.imports[id.Name] == pkg
}

func (b bootstrap) handoff(body *ast.BlockStmt) bool {
	launch := b.listener(body.List[len(body.List)-1])
	if launch == nil {
		return false
	}
	selector, ok := launch.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "ListenAndServe" {
		return false
	}
	var server, definition *ast.Ident
	switch len(launch.Args) {
	case 2:
		if !b.qualifier(selector.X, "net/http") || !b.factoryCall(launch.Args[1]) {
			return false
		}
	case 0:
		server, ok = selector.X.(*ast.Ident)
		if !ok {
			return false
		}
		definition = b.server(server)
		if definition == nil {
			return false
		}
	default:
		return false
	}

	// Any use of the server between construction and handoff could replace
	// its handler, including passing its address to a helper or storing an alias.
	valid := true
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.Ident:
			if server != nil && x.Obj == server.Obj && x != server && x != definition {
				valid = false
			}
		case *ast.SelectorExpr:
			if x != selector {
				switch x.Sel.Name {
				case "ListenAndServe", "Serve", "ServeTLS", "ListenAndServeTLS":
					valid = false
				}
			}
		}
		return valid
	})
	return valid
}

// A call in a dormant closure or conditional is not a server handoff.
func (b bootstrap) listener(stmt ast.Stmt) *ast.CallExpr {
	expr, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return nil
	}
	call, ok := expr.X.(*ast.CallExpr)
	if !ok {
		return nil
	}
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok && b.qualifier(sel.X, "log") && sel.Sel.Name == "Fatal" && len(call.Args) == 1 {
		inner, _ := call.Args[0].(*ast.CallExpr)
		return inner
	}
	return call
}

func (b bootstrap) server(id *ast.Ident) *ast.Ident {
	if id.Obj == nil {
		return nil
	}
	assign, ok := id.Obj.Decl.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return nil
	}
	literal, ok := assign.Rhs[0].(*ast.CompositeLit)
	if !ok {
		return nil
	}
	typ, ok := literal.Type.(*ast.SelectorExpr)
	if !ok || !b.qualifier(typ.X, "net/http") || typ.Sel.Name != "Server" {
		return nil
	}
	found := false
	for _, item := range literal.Elts {
		pair, ok := item.(*ast.KeyValueExpr)
		if !ok {
			return nil
		}
		key, ok := pair.Key.(*ast.Ident)
		if !ok {
			return nil
		}
		switch key.Name {
		case "Handler":
			if found || !b.factoryCall(pair.Value) {
				return nil
			}
			found = true
		case "BaseContext", "ConnContext", "ConnState":
			return nil
		}
	}
	if !found {
		return nil
	}
	decl, _ := assign.Lhs[0].(*ast.Ident)
	return decl
}

func (b bootstrap) factoryCall(x ast.Expr) bool {
	call, ok := ast.Unparen(x).(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		return b.entry.Owner == "" && fn.Name == b.entry.Name && (fn.Obj == nil || fn.Obj.Kind == ast.Fun)
	case *ast.SelectorExpr:
		if b.entry.Owner == "" || fn.Sel.Name != b.entry.Name {
			return false
		}
		typ := receiverType(fn.X)
		return typ != nil && typ.Name == b.entry.Owner && (typ.Obj == nil || typ.Obj == b.file.Scope.Lookup(typ.Name))
	}
	return false
}

// Restrict method handoffs to a receiver whose concrete package type is
// visible at the call site. The method name alone does not identify it.
func receiverType(e ast.Expr) *ast.Ident {
	if id, ok := ast.Unparen(e).(*ast.Ident); ok {
		if id.Obj == nil {
			return nil
		}
		switch d := id.Obj.Decl.(type) {
		case *ast.AssignStmt:
			if d.Tok != token.DEFINE || len(d.Rhs) != 1 {
				return nil
			}
			e = d.Rhs[0]
		case *ast.ValueSpec:
			if d.Type != nil {
				t, _ := d.Type.(*ast.Ident)
				return t
			}
			if len(d.Values) != 1 {
				return nil
			}
			e = d.Values[0]
		default:
			return nil
		}
	}
	e = ast.Unparen(e)
	if addr, ok := e.(*ast.UnaryExpr); ok && addr.Op == token.AND {
		e = ast.Unparen(addr.X)
	}
	if literal, ok := e.(*ast.CompositeLit); ok {
		t, _ := literal.Type.(*ast.Ident)
		return t
	}
	return nil
}
