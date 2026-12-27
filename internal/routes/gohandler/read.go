// Package gohandler resolves registered HTTP handlers within one Go package.
package gohandler

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/s4na/shifter/internal/routes/registration"
	"github.com/s4na/shifter/internal/source"
)

type Package struct {
	Pos           *token.FileSet
	Info          types.Info
	funcs         map[types.Object]*ast.FuncDecl
	Registrations *registration.Plan
}

func Read(root string) (*Package, error) {
	s := &Package{Pos: token.NewFileSet(), funcs: map[types.Object]*ast.FuncDecl{}}
	files, err := source.GoFiles(root, s.Pos)
	if err != nil {
		return nil, err
	}
	s.Info = types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
	cfg := types.Config{Error: func(error) {}}
	cfg.Check("input", s.Pos, files, &s.Info)
	for _, file := range files {
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && s.Info.Defs[fn.Name] != nil {
				s.funcs[s.Info.Defs[fn.Name]] = fn
			}
		}
	}
	s.Registrations = registration.Analyze(files, &s.Info)
	return s, nil
}

type Handler struct {
	Body            *ast.BlockStmt
	Writer, Request types.Object
}

func (s *Package) function(x ast.Expr) *ast.FuncDecl {
	switch expr := ast.Unparen(x).(type) {
	case *ast.Ident:
		return s.funcs[s.Info.Uses[expr]]
	case *ast.SelectorExpr:
		if _, ok := ast.Unparen(expr.X).(*ast.Ident); ok {
			return s.funcs[s.Info.Uses[expr.Sel]]
		}
	}
	return nil
}

// Resolve accepts a local function, method or literal, optionally passed to
// a single local wrapper. The wrapper itself must still be ported explicitly.
func (s *Package) Resolve(x ast.Expr) (Handler, bool) {
	wrapped := false
	if call, ok := ast.Unparen(x).(*ast.CallExpr); ok {
		wrapped = !s.Symbol(call.Fun, "net/http", "HandlerFunc")
		if len(call.Args) != 1 || call.Ellipsis.IsValid() || wrapped && s.function(call.Fun) == nil {
			return Handler{}, false
		}
		x = call.Args[0]
	}
	var sig *ast.FuncType
	var h Handler
	if lit, ok := ast.Unparen(x).(*ast.FuncLit); ok {
		sig, h.Body = lit.Type, lit.Body
	} else if fn := s.function(x); fn != nil {
		sig, h.Body = fn.Type, fn.Body
	}
	if sig == nil || sig.Results != nil || sig.TypeParams != nil {
		return Handler{}, false
	}
	fields := sig.Params.List
	if len(fields) < 2 || !wrapped && len(fields) != 2 {
		return Handler{}, false
	}
	ptr, ok := ast.Unparen(fields[1].Type).(*ast.StarExpr)
	if !ok || !s.Symbol(fields[0].Type, "net/http", "ResponseWriter") || !s.Symbol(ptr.X, "net/http", "Request") {
		return Handler{}, false
	}
	if len(fields[0].Names) != 1 || len(fields[1].Names) != 1 {
		return Handler{}, false
	}
	h.Writer = s.Info.Defs[fields[0].Names[0]]
	h.Request = s.Info.Defs[fields[1].Names[0]]
	if h.Writer == nil {
		return Handler{}, false
	}
	return h, wrapped
}
