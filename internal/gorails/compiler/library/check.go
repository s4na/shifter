package library

import (
	"go/ast"
	"go/token"
	"strconv"

	"github.com/s4na/shifter/internal/gorails/compiler/model"
	"github.com/s4na/shifter/internal/gorails/startup"
)

func New(p *model.Program, cfg startup.Config) *Policy {
	return &Policy{Program: p, Config: cfg, allowed: map[ast.Node]bool{}}
}

// Only the exact statements approved by startup.Prepare may configure the
// logger or read embedded assets. An application cannot select another sink.
func (p *Policy) setup(fn *ast.FuncDecl) {
	if fn.Name.Name != "main" || fn.Recv != nil {
		return
	}
	if p.Config.Prefix > len(fn.Body.List) || p.Config.Prefix < 0 {
		p.Reject(fn, "invalid setup prefix")
	}
	for _, stmt := range fn.Body.List[:p.Config.Prefix] {
		for n := range ast.Preorder(stmt) {
			switch n.(type) {
			case *ast.SelectorExpr, *ast.CallExpr:
				p.allowed[n] = true
			}
		}
	}
}

func (p *Policy) function(c *ast.CallExpr) string {
	if s, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr); ok {
		return p.Package(s.X, true) + "." + s.Sel.Name
	}
	return ""
}

// Keep restricted results opaque. A validation error can be tested against
// nil, but neither its text nor a normalized reference can escape to callers.
func (p *Policy) CheckFunction(fn *ast.FuncDecl) {
	p.setup(fn)
	readings := map[*ast.Object]*ast.CallExpr{}
	errors := map[*ast.Object]*ast.CallExpr{}
	allowed := map[*ast.Ident]bool{}
	for n := range ast.Preorder(fn.Body) {
		switch x := n.(type) {
		case *ast.AssignStmt:
			if len(x.Rhs) != 1 || x.Tok != token.DEFINE {
				continue
			}
			call, ok := ast.Unparen(x.Rhs[0]).(*ast.CallExpr)
			if !ok {
				continue
			}
			switch p.function(call) {
			case "time.Now":
				if len(x.Lhs) == 1 && len(call.Args) == 0 {
					bind(x.Lhs[0], readings, call, allowed)
				}
			case "reference.ParseNormalizedNamed":
				if len(x.Lhs) == 2 && len(call.Args) == 1 {
					if id, ok := x.Lhs[0].(*ast.Ident); ok && id.Name == "_" {
						bind(x.Lhs[1], errors, call, allowed)
					}
				}
			}
		case *ast.CallExpr:
			switch p.function(x) {
			case "net.SplitHostPort":
				p.allowed[x] = len(x.Args) == 1
			case "time.Since":
				if len(x.Args) == 1 {
					id, _ := ast.Unparen(x.Args[0]).(*ast.Ident)
					if id != nil && readings[id.Obj] != nil {
						allowed[id], p.allowed[x], p.allowed[readings[id.Obj]] = true, true, true
					}
				}
			case "slog.Info", "slog.Error":
				p.allowed[x] = p.Config.Logging && len(x.Args)%2 == 1 && !x.Ellipsis.IsValid()
				for i := 1; i < len(x.Args); i += 2 {
					if _, ok := literal(x.Args[i]); !ok {
						p.Reject(x, "expected literal structured log keys")
					}
				}
			}
		case *ast.BinaryExpr:
			if x.Op == token.EQL || x.Op == token.NEQ {
				id, _ := ast.Unparen(x.X).(*ast.Ident)
				other, _ := ast.Unparen(x.Y).(*ast.Ident)
				if id != nil && errors[id.Obj] != nil && other != nil && other.Name == "nil" && other.Obj == nil {
					allowed[id], p.allowed[errors[id.Obj]] = true, true
				}
			}
		}
	}
	for n := range ast.Preorder(fn.Body) {
		if id, ok := n.(*ast.Ident); ok && (readings[id.Obj] != nil || errors[id.Obj] != nil) && !allowed[id] {
			p.Reject(id, "unsupported use of opaque library result")
		}
	}
}

func bind(x ast.Expr, m map[*ast.Object]*ast.CallExpr, c *ast.CallExpr, allowed map[*ast.Ident]bool) {
	if id, ok := x.(*ast.Ident); ok && id.Obj != nil && id.Obj.Decl != nil && id.Name != "_" {
		m[id.Obj], allowed[id] = c, true
	}
}

func literal(x ast.Expr) (string, bool) {
	b, ok := ast.Unparen(x).(*ast.BasicLit)
	if !ok || b.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(b.Value)
	return s, err == nil
}
