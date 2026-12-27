package pathinputs

import (
	"go/ast"
	"go/token"
	"go/types"
)

// Match an initial request path read and a sequence of empty-string
// fallbacks. Every other statement, default or transformation stays manual.
func (s scanner) fallback(list []ast.Stmt, request types.Object) []Source {
	if len(list) < 3 {
		return nil
	}
	a, ok := list[0].(*ast.AssignStmt)
	if !ok || a.Tok != token.DEFINE || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
		return nil
	}
	id, ok := a.Lhs[0].(*ast.Ident)
	if !ok {
		return nil
	}
	value := s.Info.Defs[id]
	first, ok := s.path(a.Rhs[0], request)
	if !ok {
		return nil
	}
	key, ok := s.name(first)
	if !ok {
		return nil
	}
	out := []Source{{"path", key}}
	for _, stmt := range list[1 : len(list)-2] {
		branch, ok := stmt.(*ast.IfStmt)
		if !ok || branch.Init != nil || branch.Else != nil || len(branch.Body.List) != 1 {
			return nil
		}
		check, ok := ast.Unparen(branch.Cond).(*ast.BinaryExpr)
		if !ok || check.Op != token.EQL || !s.Same(check.X, value) {
			return nil
		}
		empty, ok := s.String(check.Y)
		if !ok || empty != "" {
			return nil
		}
		step, ok := branch.Body.List[0].(*ast.AssignStmt)
		if !ok || step.Tok != token.ASSIGN || len(step.Lhs) != 1 || len(step.Rhs) != 1 || !s.Same(step.Lhs[0], value) {
			return nil
		}
		source, ok := s.next(step.Rhs[0], request)
		if !ok {
			return nil
		}
		out = append(out, source)
	}
	arg, ok := s.returnedNumber(list[len(list)-2:])
	if !ok || !s.Same(arg, value) {
		return nil
	}
	return out
}

func (s scanner) next(x ast.Expr, request types.Object) (Source, bool) {
	if path, ok := s.path(x, request); ok {
		key, ok := s.name(path)
		return Source{"path", key}, ok
	}
	c, ok := ast.Unparen(x).(*ast.CallExpr)
	if !ok || len(c.Args) != 1 || c.Ellipsis.IsValid() {
		return Source{}, false
	}
	get, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if !ok || get.Sel.Name != "Get" {
		return Source{}, false
	}
	field, ok := ast.Unparen(get.X).(*ast.SelectorExpr)
	if !ok || field.Sel.Name != "Form" || !s.Same(field.X, request) {
		return Source{}, false
	}
	key, ok := s.name(c.Args[0])
	return Source{"form", key}, ok
}
