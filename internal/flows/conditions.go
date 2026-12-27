package flows

import (
	"go/ast"
	"go/token"
	"go/types"
	"unicode/utf8"

	"github.com/s4na/shifter/internal/routes/gohandler"
	"github.com/s4na/shifter/internal/routes/registration"
)

// Only compare a named result of the immediately preceding assignment.
// A value in a caller's shared state could be stale or shadowed.
func (b *builder) comparison(x ast.Expr, previous ast.Stmt) (Step, bool) {
	x = ast.Unparen(x)
	invert := false
	if unary, ok := x.(*ast.UnaryExpr); ok && unary.Op == token.NOT {
		invert = true
		x = ast.Unparen(unary.X)
	}
	test := Step{Op: "bool", Not: invert}
	if cmp, ok := x.(*ast.BinaryExpr); ok {
		if cmp.Op != token.EQL && cmp.Op != token.NEQ {
			return Step{}, false
		}
		test.Not = invert != (cmp.Op == token.NEQ)
		x = ast.Unparen(cmp.X)
		y := ast.Unparen(cmp.Y)
		if b.requestMethod(y) || b.literal(x) {
			x, y = y, x
		}
		if b.method && b.requestMethod(x) {
			method, ok := registration.Constant(&b.Info, y)
			if !ok || !utf8.ValidString(method) {
				return Step{}, false
			}
			test.Op, test.Value = "method", method
			return test, true
		}
		if b.Same(y, types.Universe.Lookup("true")) || b.Same(y, types.Universe.Lookup("false")) {
			test.Not = test.Not != b.Same(y, types.Universe.Lookup("false"))
		} else if b.Same(y, types.Universe.Lookup("nil")) {
			test.Op = "nil"
		} else if text, ok := b.String(y); ok && utf8.ValidString(text) {
			test.Op, test.Value = "text", text
		} else {
			return Step{}, false
		}
	}
	id, ok := x.(*ast.Ident)
	assign, isAssignment := previous.(*ast.AssignStmt)
	if !ok || !isAssignment || assign.Tok != token.DEFINE && assign.Tok != token.ASSIGN {
		return Step{}, false
	}
	for _, lhs := range assign.Lhs {
		name, ok := ast.Unparen(lhs).(*ast.Ident)
		if ok && name.Name != "_" && b.Same(id, b.Info.ObjectOf(name)) {
			test.Result = name.Name
			return test, true
		}
	}
	return Step{}, false
}

func (b *builder) literal(x ast.Expr) bool {
	if _, ok := b.String(x); ok {
		return true
	}
	for _, name := range []string{"nil", "true", "false"} {
		if b.Same(x, types.Universe.Lookup(name)) {
			return true
		}
	}
	return false
}

func (b *builder) requestMethod(x ast.Expr) bool {
	selector, ok := ast.Unparen(x).(*ast.SelectorExpr)
	return ok && selector.Sel.Name == "Method" && b.Same(selector.X, b.h.Request)
}

// A local method assignment may differ from the incoming Rack method.
// Ask for a predicate hook instead of evaluating the wrong expression.
func stableMethod(pkg *gohandler.Package, h gohandler.Handler) bool {
	if pkg.Replaced(h.Body, h.Request) {
		return false
	}
	changes := func(x ast.Expr) bool {
		switch e := ast.Unparen(x).(type) {
		case *ast.SelectorExpr:
			return e.Sel.Name == "Method" && pkg.Same(e.X, h.Request)
		case *ast.StarExpr:
			return pkg.Same(e.X, h.Request)
		}
		return false
	}
	stable := true
	ast.Inspect(h.Body, func(n ast.Node) bool {
		switch e := n.(type) {
		case *ast.AssignStmt:
			for _, lhs := range e.Lhs {
				if changes(lhs) {
					stable = false
				}
			}
		case *ast.UnaryExpr:
			if e.Op == token.AND && changes(e.X) {
				stable = false
			}
		}
		return stable
	})
	return stable
}
