// Package binding resolves direct HTTP registrations and local Go object identities.
package binding

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/servermux"
	"github.com/s4na/shifter/internal/source"
)

// Go endpoints must be bound to the actual handler declaration. Names alone
// cannot distinguish methods on unrelated receivers, aliases or shadowing.
type Package struct {
	Startup        *routes.Issue
	Pos            *token.FileSet
	Info           types.Info
	funcs          map[types.Object]*ast.FuncDecl
	db             map[types.Object]bool
	sites          map[site][]ast.Expr
	defaultMuxUsed bool
}

type declaration struct {
	typ  *ast.FuncType
	body *ast.BlockStmt
}

type site struct {
	file    string
	line    int
	pattern string
}

// Handler carries the exact request and writer objects in the selected declaration.
type Handler struct {
	Route           routes.Route
	Body            *ast.BlockStmt
	Writer, Request types.Object
}

func Load(root string) (*Package, error) {
	u := Package{Pos: token.NewFileSet(), funcs: map[types.Object]*ast.FuncDecl{}, db: map[types.Object]bool{}}
	files, err := source.GoFiles(root, u.Pos)
	if err != nil {
		return nil, err
	}
	u.Info = types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Types: map[ast.Expr]types.TypeAndValue{}}
	// Only resolve bindings inside this package. Never load the application's
	// dependencies. Check standard library symbols against their import paths.
	config := types.Config{Error: func(error) {}}
	config.Check("input", u.Pos, files, &u.Info)
	referenced := map[types.Object]bool{}
	for _, obj := range u.Info.Uses {
		referenced[obj] = true
	}
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch d := n.(type) {
			case *ast.SelectorExpr:
				// A separately registered default mux may be wrapped or
				// replaced in another function, including main or init.
				if u.Symbol(d, "net/http", "DefaultServeMux") {
					u.defaultMuxUsed = true
				}
			case *ast.FuncDecl:
				if obj := u.Info.Defs[d.Name]; obj != nil {
					u.funcs[obj] = d
				}
			case *ast.Field:
				if u.Pointer(d.Type, "database/sql", "DB") {
					for _, name := range d.Names {
						if obj := u.Info.Defs[name]; obj != nil {
							u.db[obj] = true
						}
					}
				}
			case *ast.ValueSpec:
				if d.Type != nil && u.Pointer(d.Type, "database/sql", "DB") {
					for _, name := range d.Names {
						if obj := u.Info.Defs[name]; obj != nil {
							u.db[obj] = true
						}
					}
				}
			}
			return true
		})
	}
	sites := map[site][]ast.Expr{}
	server := servermux.Find(files, &u.Info)
	for obj, fn := range u.funcs {
		// A router passed to another local function may be wrapped in middleware.
		// Accept the distinct mux constructed directly for the HTTP server.
		if fn.Body == nil || referenced[obj] && fn != server.Factory {
			continue
		}
		entries := u.registrations(fn)
		if len(entries) == 0 {
			entries = u.defaultStartup(fn)
		}
		for _, entry := range entries {
			call := entry.call
			pattern, ok := u.pattern(call.Args[0])
			if !ok {
				continue
			}
			p := u.Pos.PositionFor(call.Pos(), false)
			key := site{p.Filename, p.Line, pattern}
			sites[key] = append(sites[key], entry.handler)
		}
	}
	u.sites = sites
	return &u, nil
}

// Lookup refuses an ambiguous registration, middleware or a missing body.
func (u *Package) Lookup(r routes.Route) (Handler, string) {
	candidates := u.sites[site{r.File, r.Line, patternFor(r)}]
	if len(candidates) != 1 {
		return Handler{}, "expected unambiguous direct registration on net/http without wrappers"
	}
	fn := u.handler(candidates[0])
	args := u.Params(fn.typ, "writer", "request")
	if args == nil || fn.body == nil {
		return Handler{}, "unsupported Go handler, wrapper or signature"
	}
	return Handler{Route: r, Body: fn.body, Writer: args[0], Request: args[1]}, ""
}

func (u *Package) Function(obj types.Object) *ast.FuncDecl { return u.funcs[obj] }

func patternFor(r routes.Route) string {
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

func (u *Package) pattern(e ast.Expr) (string, bool) {
	if value, ok := u.String(e); ok {
		return value, true
	}
	add, ok := ast.Unparen(e).(*ast.BinaryExpr)
	if !ok || add.Op != token.ADD {
		return "", false
	}
	tail, ok := u.String(add.Y)
	if !ok {
		return "", false
	}
	for _, verb := range []string{"Get", "Post", "Put", "Patch", "Delete", "Head", "Options"} {
		if u.Symbol(add.X, "net/http", "Method"+verb) {
			return strings.ToUpper(verb) + tail, true
		}
	}
	return "", false
}

type registration struct {
	call    *ast.CallExpr
	handler ast.Expr
}

// The registration function is part of the behavior. Do not strip a guard,
// custom router, middleware or a second setup step to obtain a bare handler.
func (u *Package) registrations(fn *ast.FuncDecl) []registration {
	var calls []registration
	locals := map[types.Object]*ast.FuncLit{}
	var mux types.Object
	for _, field := range fn.Type.Params.List {
		if u.Pointer(field.Type, "net/http", "ServeMux") && len(field.Names) == 1 {
			if mux != nil {
				return nil
			}
			mux = u.Info.Defs[field.Names[0]]
		}
	}
	body := fn.Body.List
	for i, s := range body {
		if a := Assign(s, token.DEFINE, 1); a != nil {
			if lit, ok := ast.Unparen(a.Rhs[0]).(*ast.FuncLit); ok {
				id, ok := a.Lhs[0].(*ast.Ident)
				if !ok || id.Name == "_" || u.Info.Defs[id] == nil {
					return nil
				}
				locals[u.Info.Defs[id]] = lit
				continue
			}
			c := Call(a.Rhs[0], 0)
			if len(calls) > 0 || mux != nil || c == nil || !u.Symbol(c.Fun, "net/http", "NewServeMux") {
				return nil
			}
			mux = u.Object(a.Lhs[0])
			if mux == nil {
				return nil
			}
			continue
		}
		if ret, ok := s.(*ast.ReturnStmt); ok && i == len(body)-1 && len(ret.Results) == 1 && u.Same(ret.Results[0], mux) {
			continue
		}
		if i == len(body)-1 && u.serve(s, mux) {
			continue
		}
		c := Statement(s, 2)
		if c == nil {
			return nil
		}
		sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "Handle" && sel.Sel.Name != "HandleFunc") {
			return nil
		}
		if !u.Same(sel.X, mux) && (mux != nil || u.defaultMuxUsed || !u.Imported(sel.X, "net/http")) {
			return nil
		}
		calls = append(calls, registration{c, c.Args[1]})
	}
	if len(locals) > 0 && !u.bindLocals(fn.Body, calls, locals) {
		return nil
	}
	return calls
}

func (u *Package) serve(s ast.Stmt, mux types.Object) bool {
	c := Statement(s, -1)
	if c != nil && len(c.Args) == 1 && u.Symbol(c.Fun, "log", "Fatal") {
		c = Call(c.Args[0], 2)
	}
	if c == nil || len(c.Args) != 2 || !u.Symbol(c.Fun, "net/http", "ListenAndServe") {
		return false
	}
	if _, ok := u.String(c.Args[0]); !ok {
		return false
	}
	return u.Same(c.Args[1], mux) || mux == nil && u.Same(c.Args[1], types.Universe.Lookup("nil"))
}

func (u *Package) handler(e ast.Expr) declaration {
	if c := Call(e, 1); c != nil && u.Symbol(c.Fun, "net/http", "HandlerFunc") {
		e = c.Args[0]
	}
	var obj types.Object
	switch x := ast.Unparen(e).(type) {
	case *ast.FuncLit:
		return declaration{x.Type, x.Body}
	case *ast.Ident:
		obj = u.Info.Uses[x]
	case *ast.SelectorExpr:
		// Never evaluate a receiver expression to obtain a method value.
		if _, ok := ast.Unparen(x.X).(*ast.Ident); !ok {
			return declaration{}
		}
		obj = u.Info.Uses[x.Sel]
	}
	if decl := u.funcs[obj]; decl != nil {
		return declaration{decl.Type, decl.Body}
	}
	return declaration{}
}

// Resolve only a local function literal used directly by HandleFunc.
// Check the entire function, including closures that could reassign,
// alias or wrap the variable between registrations.
func (u *Package) bindLocals(body *ast.BlockStmt, calls []registration, locals map[types.Object]*ast.FuncLit) bool {
	allowed := map[*ast.Ident]bool{}
	used := map[types.Object]bool{}
	for i, entry := range calls {
		id, ok := ast.Unparen(entry.handler).(*ast.Ident)
		if !ok {
			continue
		}
		obj := u.Info.Uses[id]
		lit := locals[obj]
		if lit == nil {
			continue
		}
		sel, ok := ast.Unparen(entry.call.Fun).(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "HandleFunc" {
			return false
		}
		calls[i].handler = lit
		allowed[id] = true
		used[obj] = true
	}
	if len(used) != len(locals) {
		return false
	}
	valid := true
	ast.Inspect(body, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && locals[u.Info.Uses[id]] != nil && !allowed[id] {
			valid = false
		}
		return valid
	})
	return valid
}
