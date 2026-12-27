package gohandler

import (
	"go/ast"
	"go/token"
	"unicode/utf8"
)

// QueryKey identifies a direct read of one query value. The caller must
// supply the current raw query, including any changes from earlier code.
func (p *Package) QueryKey(h Handler, c *ast.CallExpr) (string, bool) {
	get, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if !ok || get.Sel.Name != "Get" || len(c.Args) != 1 || c.Ellipsis.IsValid() {
		return "", false
	}
	read, ok := ast.Unparen(get.X).(*ast.CallExpr)
	if !ok || len(read.Args) != 0 {
		return "", false
	}
	query, ok := ast.Unparen(read.Fun).(*ast.SelectorExpr)
	if !ok || query.Sel.Name != "Query" {
		return "", false
	}
	field, ok := ast.Unparen(query.X).(*ast.SelectorExpr)
	if !ok || field.Sel.Name != "URL" || !p.Same(field.X, h.Request) {
		return "", false
	}
	key, ok := p.String(c.Args[0])
	return key, ok && key != "" && utf8.ValidString(key)
}

// StableMethod excludes direct rewrites of the request method before
// considering a comparison against the incoming method.
func (pkg *Package) StableMethod(h Handler) bool {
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
