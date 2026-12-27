package gohandler

import (
	"go/ast"
	"go/types"
)

// ExtraArgument verifies a direct use of the wrapper's unchanged extra
// parameter with the same named type. External packages are never loaded.
func (s *Package) ExtraArgument(h Handler, arg, target ast.Expr) bool {
	if h.Extra == nil || len(h.Extra.Names) != 1 {
		return false
	}
	obj := s.Info.Defs[h.Extra.Names[0]]
	if !s.Same(arg, obj) || s.Replaced(h.Body, obj) {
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
