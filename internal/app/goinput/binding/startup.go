package binding

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/s4na/shifter/internal/routes"
)

// defaultStartup recognizes a sequence of unconditional package-level
// registrations followed by a direct server handoff. Only bind named
// functions. A closure can capture a value constructed by the startup code,
// which is deliberately absent from the generated server.
func (u *Package) defaultStartup(fn *ast.FuncDecl) []registration {
	obj := u.Info.Defs[fn.Name]
	if u.defaultMuxUsed || fn.Name.Name != "main" || fn.Recv != nil || obj == nil || obj.Pkg() == nil ||
		obj.Pkg().Name() != "main" || fn.Type.Params.NumFields() != 0 || fn.Type.Results != nil {
		return nil
	}
	body := fn.Body.List
	if len(body) < 2 || !u.directDefaultServer(body[len(body)-1]) {
		return nil
	}
	var calls []registration
	for _, stmt := range body[:len(body)-1] {
		c := Statement(stmt, 2)
		if c != nil && (u.Symbol(c.Fun, "net/http", "HandleFunc") || u.Symbol(c.Fun, "net/http", "Handle")) {
			if _, ok := u.pattern(c.Args[0]); !ok {
				return nil
			}
			id, ok := ast.Unparen(c.Args[1]).(*ast.Ident)
			if ok && u.funcs[u.Info.Uses[id]] != nil && u.Symbol(c.Fun, "net/http", "HandleFunc") {
				calls = append(calls, registration{c, id})
			}
			continue
		}
		if !u.setupStatement(stmt) {
			return nil
		}
	}
	if len(calls) > 0 {
		p := u.Pos.PositionFor(fn.Pos(), false)
		u.Startup = &routes.Issue{File: p.Filename, Line: p.Line, Reason: "server initialization needs a separate implementation"}
	}
	return calls
}

func (u *Package) directDefaultServer(stmt ast.Stmt) bool {
	c := Statement(stmt, -1)
	if c != nil && len(c.Args) == 1 && u.Symbol(c.Fun, "log", "Fatal") {
		c = Call(c.Args[0], 2)
	}
	if c == nil || len(c.Args) != 2 || !u.Symbol(c.Fun, "net/http", "ListenAndServe") ||
		!u.Same(c.Args[1], types.Universe.Lookup("nil")) {
		return false
	}
	for n := range ast.Preorder(c.Args[0]) {
		switch n.(type) {
		case *ast.Ident, *ast.BasicLit, *ast.BinaryExpr, *ast.ParenExpr:
		default:
			return false
		}
	}
	return true
}

// Keep flow-changing statements and arbitrary startup calls out of the
// fallback. A static route alone does not rule out middleware.
func (u *Package) setupStatement(stmt ast.Stmt) bool {
	switch v := stmt.(type) {
	case *ast.IfStmt:
		if v.Init != nil || v.Else != nil || len(v.Body.List) != 1 {
			return false
		}
		if c := Statement(v.Body.List[0], 1); c != nil {
			return u.Same(c.Fun, types.Universe.Lookup("panic")) && u.ErrorTest(v.Cond, u.Object(c.Args[0]))
		}
		a := Assign(v.Body.List[0], token.ASSIGN, 1)
		cond, ok := ast.Unparen(v.Cond).(*ast.BinaryExpr)
		if !ok || a == nil || cond.Op != token.EQL || !u.Same(a.Lhs[0], u.Object(cond.X)) {
			return false
		}
		_, literal := u.String(a.Rhs[0])
		test, constant := u.String(cond.Y)
		return literal && constant && test == ""
	case *ast.AssignStmt:
		if v.Tok != token.DEFINE || len(v.Rhs) != 1 {
			return false
		}
	case *ast.ExprStmt:
	default:
		return false
	}
	for node := range ast.Preorder(stmt) {
		switch n := node.(type) {
		case *ast.CallExpr:
			if !u.Symbol(n.Fun, "os", "Getenv") && !u.Symbol(n.Fun, "text/template", "ParseFS") &&
				!u.Symbol(n.Fun, "html/template", "ParseFS") && !u.Symbol(n.Fun, "log/slog", "SetDefault") &&
				!u.Symbol(n.Fun, "log/slog", "New") && !u.Symbol(n.Fun, "log/slog", "NewJSONHandler") &&
				!u.Symbol(n.Fun, "log/slog", "NewTextHandler") {
				return false
			}
		case *ast.FuncLit, *ast.UnaryExpr:
			return false
		}
	}
	return true
}
