package gohandler

import (
	"go/ast"
	"go/token"
	"go/types"
)

// ExtraArgument verifies a direct use of the wrapper's unchanged extra
// parameter with the same named type. External packages are never loaded.
func (s *Package) ExtraArgument(h Handler, arg, target ast.Expr) bool {
	if h.Extra == nil || len(h.Extra.Names) != 1 {
		return false
	}
	obj := s.Info.Defs[h.Extra.Names[0]]
	if !s.Same(arg, obj) || !s.firstUse(h.Body, obj, arg.Pos()) || s.Replaced(h.Body, obj) {
		return false
	}
	switch src := ast.Unparen(h.Extra.Type).(type) {
	case *ast.Ident:
		typ, ok := s.Object(src).(*types.TypeName)
		return ok && typ.Pkg() != nil && s.Same(target, typ)
	case *ast.SelectorExpr:
		pkg, ok := s.Object(src.X).(*types.PkgName)
		return ok && pkg.Imported() != nil && s.Symbol(target, pkg.Imported().Path(), src.Sel.Name)
	}
	return false
}

// Requiring the first use also excludes earlier writes through fields,
// pointer receivers or aliases without attempting alias analysis.
func (s *Package) firstUse(body *ast.BlockStmt, obj types.Object, pos token.Pos) bool {
	prior := false
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil || n.Pos() >= pos || prior {
			return false
		}
		if id, ok := n.(*ast.Ident); ok && s.Info.Uses[id] == obj {
			prior = true
		}
		return !prior
	})
	return !prior
}
