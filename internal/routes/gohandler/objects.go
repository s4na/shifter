package gohandler

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
)

func (s *Package) Same(x ast.Expr, obj types.Object) bool {
	id, ok := ast.Unparen(x).(*ast.Ident)
	return ok && obj != nil && s.Info.Uses[id] == obj
}

func (s *Package) String(x ast.Expr) (string, bool) {
	v := s.Info.Types[x]
	if v.Value == nil || v.Value.Kind() != constant.String {
		return "", false
	}
	// In particular, a named string type can override fmt.Fprint.
	if _, ok := types.Unalias(v.Type).(*types.Basic); !ok {
		return "", false
	}
	return constant.StringVal(v.Value), true
}

// Replaced detects reassignment or taking the address of a parameter.
func (s *Package) Replaced(body *ast.BlockStmt, obj types.Object) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, dest := range x.Lhs {
				if s.Same(dest, obj) {
					found = true
				}
			}
		case *ast.IncDecStmt:
			found = found || s.Same(x.X, obj)
		case *ast.RangeStmt:
			if x.Tok == token.ASSIGN && (s.Same(x.Key, obj) || s.Same(x.Value, obj)) {
				found = true
			}
		case *ast.UnaryExpr:
			if x.Op == token.AND && s.Same(x.X, obj) {
				found = true
			}
		}
		return !found
	})
	return found
}
