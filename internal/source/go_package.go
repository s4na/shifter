package source

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
)

// GoPackage keeps references and declarations from one local parse.
// Imports stay unresolved. A match says nothing about runtime reachability.
type GoPackage struct {
	Pos   *token.FileSet
	Info  types.Info
	funcs map[types.Object]*ast.FuncDecl
	Files []*ast.File
}

func InspectGo(root string) (*GoPackage, error) {
	return inspectGo(root, parser.SkipObjectResolution)
}

// InspectGoDeclarations retains local ast.Objects for the handler compiler.
// Bindings and route positions refer to the same parse of each source file.
func InspectGoDeclarations(root string) (*GoPackage, error) {
	return inspectGo(root, parser.ParseComments)
}

func inspectGo(root string, mode parser.Mode) (*GoPackage, error) {
	s := &GoPackage{Pos: token.NewFileSet(), funcs: map[types.Object]*ast.FuncDecl{}}
	files, err := goFiles(root, s.Pos, mode)
	if err != nil {
		return nil, err
	}
	s.Info = types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
	if mode&parser.SkipObjectResolution == 0 {
		s.Info.Selections = map[*ast.SelectorExpr]*types.Selection{}
	}
	cfg := types.Config{Error: func(error) {}}
	cfg.Check("input", s.Pos, files, &s.Info)
	for _, file := range files {
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && s.Info.Defs[fn.Name] != nil {
				s.funcs[s.Info.Defs[fn.Name]] = fn
			}
		}
	}
	s.Files = files
	return s, nil
}

// Object identifies a reference, including a selected field or method.
func (s *GoPackage) Object(x ast.Expr) types.Object {
	switch expr := ast.Unparen(x).(type) {
	case *ast.Ident:
		return s.Info.Uses[expr]
	case *ast.SelectorExpr:
		return s.Info.Uses[expr.Sel]
	}
	return nil
}

func (s *GoPackage) Function(x ast.Expr) *ast.FuncDecl {
	if sel, ok := ast.Unparen(x).(*ast.SelectorExpr); ok {
		if _, simple := ast.Unparen(sel.X).(*ast.Ident); !simple {
			return nil
		}
	}
	return s.funcs[s.Object(x)]
}

func (s *GoPackage) Symbol(x ast.Expr, path, name string) bool {
	sel, ok := ast.Unparen(x).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	id, ok := ast.Unparen(sel.X).(*ast.Ident)
	if !ok {
		return false
	}
	pkg, ok := s.Info.Uses[id].(*types.PkgName)
	return ok && pkg.Imported().Path() == path
}
