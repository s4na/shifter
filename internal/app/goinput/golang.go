package goinput

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strings"
	"unicode/utf8"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/source"
)

// Go endpoints must be bound to the actual handler declaration. Names alone
// cannot distinguish methods on unrelated receivers, aliases or shadowing.
type goUnit struct {
	pos            *token.FileSet
	info           types.Info
	funcs          map[types.Object]*ast.FuncDecl
	db             map[types.Object]bool
	queries        []queries.Query
	defaultMuxUsed bool
}

type goHandler struct {
	typ  *ast.FuncType
	body *ast.BlockStmt
}

type goSite struct {
	file    string
	line    int
	pattern string
}

func readHandlers(root string, registered []routes.Route, selects []queries.Query) (endpoint.Report, error) {
	u := goUnit{pos: token.NewFileSet(), queries: selects, funcs: map[types.Object]*ast.FuncDecl{}, db: map[types.Object]bool{}}
	files, err := source.GoFiles(root, u.pos)
	if err != nil {
		return endpoint.Report{}, err
	}
	u.info = types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Types: map[ast.Expr]types.TypeAndValue{}}
	// Only resolve bindings inside this package. Never load the application's
	// dependencies. Check standard library symbols against their import paths.
	config := types.Config{Error: func(error) {}}
	config.Check("input", u.pos, files, &u.info)
	referenced := map[types.Object]bool{}
	for _, obj := range u.info.Uses {
		referenced[obj] = true
	}
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch d := n.(type) {
			case *ast.SelectorExpr:
				// A separately registered default mux may be wrapped or
				// replaced in another function, including main or init.
				if u.symbol(d, "net/http", "DefaultServeMux") {
					u.defaultMuxUsed = true
				}
			case *ast.FuncDecl:
				if obj := u.info.Defs[d.Name]; obj != nil {
					u.funcs[obj] = d
				}
			case *ast.Field:
				if u.pointer(d.Type, "database/sql", "DB") {
					for _, name := range d.Names {
						if obj := u.info.Defs[name]; obj != nil {
							u.db[obj] = true
						}
					}
				}
			case *ast.ValueSpec:
				if d.Type != nil && u.pointer(d.Type, "database/sql", "DB") {
					for _, name := range d.Names {
						if obj := u.info.Defs[name]; obj != nil {
							u.db[obj] = true
						}
					}
				}
			}
			return true
		})
	}
	sites := map[goSite][]ast.Expr{}
	for obj, fn := range u.funcs {
		// A router passed to another local function may be wrapped in middleware.
		if fn.Body == nil || referenced[obj] {
			continue
		}
		for _, call := range u.registrations(fn) {
			pattern, ok := u.pattern(call.Args[0])
			if !ok {
				continue
			}
			p := u.pos.PositionFor(call.Pos(), false)
			key := goSite{p.Filename, p.Line, pattern}
			sites[key] = append(sites[key], call.Args[1])
		}
	}
	out := endpoint.Report{}
	for _, r := range registered {
		key := goSite{r.File, r.Line, goPattern(r)}
		candidates := sites[key]
		if len(candidates) != 1 {
			out.Issues = append(out.Issues, routes.Issue{File: r.File, Line: r.Line, Reason: "expected unambiguous direct registration on net/http without wrappers"})
			continue
		}
		handler := u.handler(candidates[0])
		args := u.params(handler.typ, "writer", "request")
		switch {
		case args == nil || handler.body == nil:
			out.Issues = append(out.Issues, routes.Issue{File: r.File, Line: r.Line, Reason: "unsupported Go handler, wrapper or signature"})
		default:
			ep := endpoint.Spec{Route: r, Status: 200}
			if u.execReply(&ep, handler.body.List, args[0], args[1]) || u.staticReply(&ep, handler.body.List, args[0]) || u.readReply(&ep, handler.body.List, args[0], args[1]) {
				out.Endpoints = append(out.Endpoints, ep)
			} else {
				p := u.pos.PositionFor(handler.body.Pos(), false)
				out.Issues = append(out.Issues, routes.Issue{File: p.Filename, Line: p.Line, Reason: "unsupported Go handler statements, query or response conversion"})
			}
		}
	}
	return out, nil
}

func (u *goUnit) object(e ast.Expr) types.Object {
	if e == nil {
		return nil
	}
	id, _ := ast.Unparen(e).(*ast.Ident)
	if id == nil {
		return nil
	}
	return u.info.ObjectOf(id)
}

func (u *goUnit) same(e ast.Expr, obj types.Object) bool {
	return obj != nil && u.object(e) == obj
}

func (u *goUnit) pkg(e ast.Expr, path string) bool {
	p, ok := u.object(e).(*types.PkgName)
	return ok && p.Imported().Path() == path
}

func (u *goUnit) symbol(e ast.Expr, path, name string) bool {
	s, ok := ast.Unparen(e).(*ast.SelectorExpr)
	return ok && s.Sel.Name == name && u.pkg(s.X, path)
}

func (u *goUnit) pointer(e ast.Expr, path, name string) bool {
	star, ok := ast.Unparen(e).(*ast.StarExpr)
	return ok && u.symbol(star.X, path, name)
}

func (u *goUnit) str(e ast.Expr) (string, bool) {
	v := u.info.Types[e].Value
	if v == nil || v.Kind() != constant.String {
		return "", false
	}
	s := constant.StringVal(v)
	return s, utf8.ValidString(s)
}

// Match a direct call with exactly n arguments. A negative n means a
// variable argument count, never a dynamic slice expansion.
func goCall(e ast.Expr, n int) *ast.CallExpr {
	c, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || c.Ellipsis.IsValid() || n >= 0 && len(c.Args) != n {
		return nil
	}
	return c
}

func goStmt(s ast.Stmt, n int) *ast.CallExpr {
	expr, ok := s.(*ast.ExprStmt)
	if !ok {
		return nil
	}
	return goCall(expr.X, n)
}

func goAssign(s ast.Stmt, tok token.Token, count int) *ast.AssignStmt {
	a, ok := s.(*ast.AssignStmt)
	if !ok || a.Tok != tok || len(a.Lhs) != count || len(a.Rhs) != 1 {
		return nil
	}
	return a
}

func (u *goUnit) method(c *ast.CallExpr, obj types.Object, name string) bool {
	if c == nil {
		return false
	}
	sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	return ok && sel.Sel.Name == name && u.same(sel.X, obj)
}

func (u *goUnit) params(t *ast.FuncType, kinds ...string) []types.Object {
	if t == nil || t.Results != nil || t.TypeParams != nil || len(t.Params.List) != len(kinds) {
		return nil
	}
	args := make([]types.Object, len(kinds))
	for i, kind := range kinds {
		field := t.Params.List[i]
		switch kind {
		case "writer":
			if !u.symbol(field.Type, "net/http", "ResponseWriter") {
				return nil
			}
		case "request":
			if !u.pointer(field.Type, "net/http", "Request") {
				return nil
			}
		case "rows":
			if !u.pointer(field.Type, "database/sql", "Rows") {
				return nil
			}
		case "any", "error", "int":
			if iface, ok := ast.Unparen(field.Type).(*ast.InterfaceType); kind == "any" && ok && len(iface.Methods.List) == 0 {
				break
			}
			if !u.same(field.Type, types.Universe.Lookup(kind)) {
				return nil
			}
		default:
			return nil
		}
		if len(field.Names) == 0 {
			continue
		}
		if len(field.Names) != 1 {
			return nil
		}
		args[i] = u.info.Defs[field.Names[0]]
	}
	return args
}

func goPattern(r routes.Route) string {
	parts := strings.Split(r.Path, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, ":") {
			parts[i] = "{" + part[1:] + "}"
		}
		if strings.HasPrefix(part, "*") {
			parts[i] = "{" + part[1:] + "...}"
		}
	}
	if r.Path == "/" {
		parts[1] = "{$}"
	}
	return r.Method + " " + strings.Join(parts, "/")
}

func (u *goUnit) pattern(e ast.Expr) (string, bool) {
	if value, ok := u.str(e); ok {
		return value, true
	}
	add, ok := ast.Unparen(e).(*ast.BinaryExpr)
	if !ok || add.Op != token.ADD {
		return "", false
	}
	tail, ok := u.str(add.Y)
	if !ok {
		return "", false
	}
	for _, verb := range []string{"Get", "Post", "Put", "Patch", "Delete", "Head", "Options"} {
		if u.symbol(add.X, "net/http", "Method"+verb) {
			return strings.ToUpper(verb) + tail, true
		}
	}
	return "", false
}

// The registration function is part of the behavior. Do not strip a guard,
// custom router, middleware or a second setup step to obtain a bare handler.
func (u *goUnit) registrations(fn *ast.FuncDecl) []*ast.CallExpr {
	var calls []*ast.CallExpr
	var mux types.Object
	for _, field := range fn.Type.Params.List {
		if u.pointer(field.Type, "net/http", "ServeMux") && len(field.Names) == 1 {
			if mux != nil {
				return nil
			}
			mux = u.info.Defs[field.Names[0]]
		}
	}
	body := fn.Body.List
	for i, s := range body {
		if i == 0 && mux == nil {
			if a := goAssign(s, token.DEFINE, 1); a != nil {
				c := goCall(a.Rhs[0], 0)
				if c == nil || !u.symbol(c.Fun, "net/http", "NewServeMux") {
					return nil
				}
				mux = u.object(a.Lhs[0])
				if mux == nil {
					return nil
				}
				continue
			}
		}
		if ret, ok := s.(*ast.ReturnStmt); ok && i == len(body)-1 && len(ret.Results) == 1 && u.same(ret.Results[0], mux) {
			continue
		}
		if i == len(body)-1 && u.serve(s, mux) {
			continue
		}
		c := goStmt(s, 2)
		if c == nil {
			return nil
		}
		sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "Handle" && sel.Sel.Name != "HandleFunc") {
			return nil
		}
		if !u.same(sel.X, mux) && (mux != nil || u.defaultMuxUsed || !u.pkg(sel.X, "net/http")) {
			return nil
		}
		calls = append(calls, c)
	}
	return calls
}

func (u *goUnit) serve(s ast.Stmt, mux types.Object) bool {
	c := goStmt(s, -1)
	if c != nil && len(c.Args) == 1 && u.symbol(c.Fun, "log", "Fatal") {
		c = goCall(c.Args[0], 2)
	}
	if c == nil || len(c.Args) != 2 || !u.symbol(c.Fun, "net/http", "ListenAndServe") {
		return false
	}
	if _, ok := u.str(c.Args[0]); !ok {
		return false
	}
	return u.same(c.Args[1], mux) || mux == nil && u.same(c.Args[1], types.Universe.Lookup("nil"))
}

func (u *goUnit) handler(e ast.Expr) goHandler {
	if c := goCall(e, 1); c != nil && u.symbol(c.Fun, "net/http", "HandlerFunc") {
		e = c.Args[0]
	}
	var obj types.Object
	switch x := ast.Unparen(e).(type) {
	case *ast.FuncLit:
		return goHandler{x.Type, x.Body}
	case *ast.Ident:
		obj = u.info.Uses[x]
	case *ast.SelectorExpr:
		// Never evaluate a receiver expression to obtain a method value.
		if _, ok := ast.Unparen(x.X).(*ast.Ident); !ok {
			return goHandler{}
		}
		obj = u.info.Uses[x.Sel]
	}
	if decl := u.funcs[obj]; decl != nil {
		return goHandler{decl.Type, decl.Body}
	}
	return goHandler{}
}
