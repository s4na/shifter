package factory

import (
	"go/ast"
	"go/token"
	"go/types"
)

type index struct {
	prefix    int
	info      types.Info
	functions map[types.Object]*ast.FuncDecl
	fields    map[types.Object]bool
}

// Resolve local declarations, including methods in other files. No importer:
// even a missing external package must never trigger a module lookup.
func indexPackage(pos *token.FileSet, files []*ast.File) *index {
	idx := &index{functions: map[types.Object]*ast.FuncDecl{}, fields: map[types.Object]bool{}}
	idx.info = types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Types: map[ast.Expr]types.TypeAndValue{}}
	conf := types.Config{Error: func(error) {}}
	conf.Check("input", pos, files, &idx.info)
	for _, file := range files {
		for node := range ast.Preorder(file) {
			switch n := node.(type) {
			case *ast.FuncDecl:
				if obj := idx.info.Defs[n.Name]; obj != nil && n.Body != nil {
					idx.functions[obj] = n
				}
			case *ast.StructType:
				// The generated program recreates this value on every
				// request. Do not reset additional application state.
				if n.Fields.NumFields() == 1 {
					field := n.Fields.List[0]
					if len(field.Names) == 1 && idx.muxType(field.Type) {
						idx.fields[idx.info.Defs[field.Names[0]]] = true
					}
				}
			}
		}
	}
	return idx
}

func (idx *index) object(x ast.Expr) types.Object {
	id, _ := ast.Unparen(x).(*ast.Ident)
	return idx.info.Uses[id]
}

func (idx *index) symbol(x ast.Expr, path, name string) bool {
	s, ok := ast.Unparen(x).(*ast.SelectorExpr)
	if !ok || s.Sel.Name != name {
		return false
	}
	p, ok := idx.object(s.X).(*types.PkgName)
	return ok && p.Imported().Path() == path
}

func (idx *index) muxType(x ast.Expr) bool {
	ptr, ok := ast.Unparen(x).(*ast.StarExpr)
	return ok && idx.symbol(ptr.X, "net/http", "ServeMux")
}

func (idx *index) localFunction(call *ast.CallExpr) *ast.FuncDecl {
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		return idx.functions[idx.info.Uses[f]]
	case *ast.SelectorExpr:
		if _, ok := idx.object(f.X).(*types.Var); ok {
			return idx.functions[idx.info.Uses[f.Sel]]
		}
	}
	return nil
}

// A mux can be a local variable or the sole initializer in a fresh
// receiver. Follow the binding, not the spelling of the receiver.
type binding struct {
	base, field types.Object
}

func (idx *index) matches(m binding, x ast.Expr) bool {
	if m.base == nil {
		p, ok := idx.object(x).(*types.PkgName)
		return ok && p.Imported().Path() == "net/http"
	}
	if m.field != nil {
		s, ok := ast.Unparen(x).(*ast.SelectorExpr)
		if !ok || idx.info.Uses[s.Sel] != m.field {
			return false
		}
		x = s.X
	}
	return idx.object(x) == m.base
}

func (idx *index) fresh(a *ast.AssignStmt) (binding, bool) {
	if a.Tok != token.DEFINE || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
		return binding{}, false
	}
	name, _ := a.Lhs[0].(*ast.Ident)
	m := binding{base: idx.info.Defs[name]}
	value := ast.Unparen(a.Rhs[0])
	if ref, ok := value.(*ast.UnaryExpr); ok && ref.Op == token.AND {
		value = ast.Unparen(ref.X)
		if _, literal := value.(*ast.CompositeLit); !literal {
			return binding{}, false
		}
	}
	if lit, ok := value.(*ast.CompositeLit); ok && len(lit.Elts) == 1 {
		pair, ok := lit.Elts[0].(*ast.KeyValueExpr)
		if !ok {
			return binding{}, false
		}
		m.field = idx.object(pair.Key)
		if m.field == nil || !idx.fields[m.field] {
			return binding{}, false
		}
		value = ast.Unparen(pair.Value)
	}
	call, ok := value.(*ast.CallExpr)
	return m, m.base != nil && ok && len(call.Args) == 0 && idx.symbol(call.Fun, "net/http", "NewServeMux")
}

func (idx *index) listen(stmt ast.Stmt, m binding) bool {
	call := statementCall(stmt)
	if call != nil && len(call.Args) == 1 && idx.symbol(call.Fun, "log", "Fatal") {
		call, _ = call.Args[0].(*ast.CallExpr)
	}
	if call == nil || len(call.Args) != 2 || !idx.symbol(call.Fun, "net/http", "ListenAndServe") {
		return false
	}
	address, ok := call.Args[0].(*ast.BasicLit)
	if !ok || address.Kind != token.STRING {
		return false
	}
	if m.base == nil {
		return idx.object(call.Args[1]) == types.Universe.Lookup("nil")
	}
	return idx.matches(m, call.Args[1])
}

func statementCall(stmt ast.Stmt) *ast.CallExpr {
	if expr, ok := stmt.(*ast.ExprStmt); ok {
		call, _ := ast.Unparen(expr.X).(*ast.CallExpr)
		return call
	}
	return nil
}

func (idx *index) construction(fn *ast.FuncDecl) []*ast.CallExpr {
	main := fn.Recv == nil && fn.Name.Name == "main"
	body := fn.Body.List
	if main {
		body = body[idx.prefix:]
	}
	if len(body) < 2 || fn.Type.Params.NumFields() != 0 {
		return nil
	}
	var m binding
	if first, ok := body[0].(*ast.AssignStmt); ok {
		m, ok = idx.fresh(first)
		if !ok {
			return nil
		}
		body = body[1:]
	} else if !main {
		return nil
	}
	last := body[len(body)-1]
	if main {
		if !idx.listen(last, m) {
			return nil
		}
	} else if ret, ok := last.(*ast.ReturnStmt); !ok || len(ret.Results) != 1 || !idx.matches(m, ret.Results[0]) {
		return nil
	}
	walk := setup{index: idx, seen: map[*ast.FuncDecl]bool{fn: true}}
	if !walk.register(body[:len(body)-1], m) {
		return nil
	}
	return walk.calls
}

type setup struct {
	*index
	seen  map[*ast.FuncDecl]bool
	calls []*ast.CallExpr
}

// A helper must receive this exact mux (or its owner) and contain only
// further registrations. Never replay a side effect as part of setup.
func (s *setup) register(body []ast.Stmt, m binding) bool {
	for _, stmt := range body {
		call := statementCall(stmt)
		if call == nil {
			return false
		}
		sel, _ := ast.Unparen(call.Fun).(*ast.SelectorExpr)
		if sel != nil && (sel.Sel.Name == "Handle" || sel.Sel.Name == "HandleFunc") {
			if !s.matches(m, sel.X) || len(call.Args) != 2 || !s.handler(call.Args[1]) {
				return false
			}
			s.calls = append(s.calls, call)
			continue
		}
		fn := s.localFunction(call)
		if fn == nil || s.seen[fn] || fn.Type.Results != nil || fn.Type.Params.NumFields() != len(call.Args) {
			return false
		}
		s.seen[fn] = true
		var next binding
		switch {
		case len(call.Args) == 0 && m.field != nil && sel != nil && s.object(sel.X) == m.base:
			if fn.Recv == nil || len(fn.Recv.List) != 1 || len(fn.Recv.List[0].Names) != 1 {
				return false
			}
			next = binding{base: s.info.Defs[fn.Recv.List[0].Names[0]], field: m.field}
		case len(call.Args) == 1 && m.base != nil && s.matches(m, call.Args[0]):
			param := fn.Type.Params.List[0]
			if len(param.Names) != 1 || !s.muxType(param.Type) {
				return false
			}
			next.base = s.info.Defs[param.Names[0]]
		default:
			return false
		}
		if next.base == nil || !s.register(fn.Body.List, next) {
			return false
		}
	}
	return len(body) > 0
}
