// Package row relates the positions in a single Go Scan call to members
// of the returned object. It never implements driver or Scanner behavior.
package row

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/s4na/shifter/internal/source"
)

type Layout struct {
	Destinations   []Destination `json:"-"`
	CustomReceiver bool          `json:"custom_receiver"`
	Scan           string        `json:"scan"`
	Helper         string        `json:"helper,omitempty"`
	Columns        []Column      `json:"columns"`
}

type Column struct {
	Position int    `json:"position"`
	Field    string `json:"field,omitempty"`
}

type scanner struct{ *source.GoPackage }

// Inspect accepts just a Scan followed by the return of that row and
// error. The query can also be the sole argument of a local scan helper.
func Inspect(pkg *source.GoPackage, fn *ast.FuncDecl, query *ast.CallExpr) *Layout {
	s := scanner{pkg}
	if !s.pair(fn) {
		return nil
	}
	owner := fn
	direct := func(x ast.Expr) bool { return ast.Unparen(x) == query }
	var helper string
	if len(fn.Body.List) == 1 {
		ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 1 {
			return nil
		}
		c, ok := ast.Unparen(ret.Results[0]).(*ast.CallExpr)
		if !ok || len(c.Args) != 1 || ast.Unparen(c.Args[0]) != query || c.Ellipsis.IsValid() {
			return nil
		}
		owner = pkg.Function(c.Fun)
		if !s.pair(owner) || owner.Recv != nil || len(owner.Type.Params.List) != 1 {
			return nil
		}
		params := owner.Type.Params.List[0]
		if len(params.Names) != 1 {
			return nil
		}
		arg := s.Info.Defs[params.Names[0]]
		if arg == nil {
			return nil
		}
		direct = func(x ast.Expr) bool { return pkg.Object(x) == arg }
		helper = s.at(owner)
	}
	scan, target := s.statement(owner)
	if scan == nil || scan.Ellipsis.IsValid() || len(scan.Args) == 0 || target == nil {
		return nil
	}
	method, ok := ast.Unparen(scan.Fun).(*ast.SelectorExpr)
	if !ok || method.Sel.Name != "Scan" || !direct(method.X) {
		return nil
	}
	layout := Layout{Scan: s.at(scan), Helper: helper, Destinations: s.destinations(scan, target)}
	found := false
	for i, x := range scan.Args {
		col := Column{Position: i + 1}
		if addr, ok := ast.Unparen(x).(*ast.UnaryExpr); ok && addr.Op == token.AND {
			if member, ok := ast.Unparen(addr.X).(*ast.SelectorExpr); ok && pkg.Object(member.X) == target {
				col.Field = member.Sel.Name
				found = true
			}
		}
		layout.Columns = append(layout.Columns, col)
	}
	if !found {
		return nil
	}
	return &layout
}

func (s scanner) at(n ast.Node) string { return s.Pos.PositionFor(n.Pos(), false).String() }

func (s scanner) pair(fn *ast.FuncDecl) bool {
	if fn == nil || fn.Body == nil || fn.Type.TypeParams != nil || fn.Type.Results == nil {
		return false
	}
	results := fn.Type.Results.List
	return len(results) == 2 && len(results[0].Names) <= 1 && len(results[1].Names) <= 1 && s.Object(results[1].Type) == types.Universe.Lookup("error")
}

func (s scanner) statement(fn *ast.FuncDecl) (*ast.CallExpr, types.Object) {
	body := fn.Body.List
	if len(body) != 2 && len(body) != 3 {
		return nil, nil
	}
	ret, ok := body[len(body)-1].(*ast.ReturnStmt)
	if !ok {
		return nil, nil
	}
	a, ok := body[len(body)-2].(*ast.AssignStmt)
	if !ok || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
		return nil, nil
	}
	call, ok := ast.Unparen(a.Rhs[0]).(*ast.CallExpr)
	if !ok {
		return nil, nil
	}
	results := fn.Type.Results.List
	if len(body) == 2 {
		if len(results[0].Names) != 1 || len(results[1].Names) != 1 || a.Tok != token.ASSIGN || len(ret.Results) != 0 {
			return nil, nil
		}
		err := s.Info.Defs[results[1].Names[0]]
		if err == nil || s.Object(a.Lhs[0]) != err {
			return nil, nil
		}
		return call, s.Info.Defs[results[0].Names[0]]
	}
	if a.Tok != token.DEFINE || len(ret.Results) != 2 {
		return nil, nil
	}
	dest, ok := a.Lhs[0].(*ast.Ident)
	if !ok || s.Info.Defs[dest] == nil || s.Object(ret.Results[1]) != s.Info.Defs[dest] {
		return nil, nil
	}
	decl, ok := body[0].(*ast.DeclStmt)
	if !ok {
		return nil, nil
	}
	g, ok := decl.Decl.(*ast.GenDecl)
	if !ok || g.Tok != token.VAR || len(g.Specs) != 1 {
		return nil, nil
	}
	v, ok := g.Specs[0].(*ast.ValueSpec)
	if !ok || len(v.Values) > 0 || len(v.Names) != 1 || s.Object(ret.Results[0]) != s.Info.Defs[v.Names[0]] {
		return nil, nil
	}
	return call, s.Info.Defs[v.Names[0]]
}
