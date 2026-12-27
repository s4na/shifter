// Package gohandler resolves registered HTTP handlers within one Go package.
package gohandler

import (
	"go/ast"
	"go/types"

	"github.com/s4na/shifter/internal/routes/registration"
	"github.com/s4na/shifter/internal/source"
)

type Package struct {
	*source.GoPackage
	Registrations *registration.Plan
}

func Read(root string) (*Package, error) {
	p, err := source.InspectGo(root)
	if err != nil {
		return nil, err
	}
	return &Package{GoPackage: p, Registrations: registration.Analyze(p.Files, &p.Info)}, nil
}

type Handler struct {
	// Extra is a single named third parameter passed by a wrapper.
	Extra           *ast.Field
	Body            *ast.BlockStmt
	Writer, Request types.Object
	Receiver        types.Object
}

// Resolve accepts a local function, method or literal, optionally passed to
// a single local wrapper. The wrapper itself must still be ported explicitly.
func (s *Package) Resolve(x ast.Expr) (Handler, bool) {
	wrapped := false
	if call, ok := ast.Unparen(x).(*ast.CallExpr); ok {
		wrapped = !s.Symbol(call.Fun, "net/http", "HandlerFunc")
		if len(call.Args) != 1 || call.Ellipsis.IsValid() || wrapped && s.Function(call.Fun) == nil {
			return Handler{}, false
		}
		x = call.Args[0]
	}
	var sig *ast.FuncType
	var h Handler
	if lit, ok := ast.Unparen(x).(*ast.FuncLit); ok {
		sig, h.Body = lit.Type, lit.Body
	} else if fn := s.Function(x); fn != nil {
		sig, h.Body = fn.Type, fn.Body
		if fn.Recv != nil && len(fn.Recv.List) == 1 && len(fn.Recv.List[0].Names) == 1 {
			h.Receiver = s.Info.Defs[fn.Recv.List[0].Names[0]]
		}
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
	if wrapped && len(fields) == 3 && len(fields[2].Names) == 1 {
		h.Extra = fields[2]
	}
	h.Writer = s.Info.Defs[fields[0].Names[0]]
	h.Request = s.Info.Defs[fields[1].Names[0]]
	if h.Writer == nil {
		return Handler{}, false
	}
	return h, wrapped
}
