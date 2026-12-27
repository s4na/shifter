package control

import (
	"go/ast"
	"go/token"
	"go/types"
	"unicode/utf8"

	"github.com/s4na/shifter/internal/routes/gohandler"
)

// Lookup binds one call to the declaration, even when two closures have
// the same signature. Names are source labels, not Ruby variable names.
type Lookup struct {
	Declaration string `json:"declaration"`
	Argument    string `json:"argument"`
	Value       string `json:"value"`
	Found       string `json:"found"`
}

// Require both the declaration and every use to be direct statements
// of the outer handler. Never reuse a result from a previous iteration.
func (ops Plan) locals(p *gohandler.Package, h gohandler.Handler) bool {
	for _, stmt := range h.Body.List {
		assign, ok := stmt.(*ast.AssignStmt)
		if !ok || assign.Tok != token.DEFINE || len(assign.Rhs) != 1 || len(assign.Lhs) != 1 {
			continue
		}
		lit, ok := ast.Unparen(assign.Rhs[0]).(*ast.FuncLit)
		if !ok {
			continue
		}
		name, ok := assign.Lhs[0].(*ast.Ident)
		if !ok || p.Info.Defs[name] == nil || !signature(p, lit) || !localBody(p, h, lit) {
			return false
		}
		ops[stmt] = Operation{Kind: "lookup"}
		if !ops.calls(p, h, stmt, p.Info.Defs[name]) {
			return false
		}
	}
	return true
}

func signature(p *gohandler.Package, lit *ast.FuncLit) bool {
	t, ok := p.Info.TypeOf(lit).(*types.Signature)
	if !ok || t.Variadic() || t.Params().Len() != 1 || t.Results().Len() != 2 {
		return false
	}
	return types.Identical(t.Params().At(0).Type(), types.Typ[types.String]) &&
		types.Identical(t.Results().At(0).Type(), types.Typ[types.String]) &&
		types.Identical(t.Results().At(1).Type(), types.Typ[types.Bool])
}

// The hook owns the whole function. Exclude direct interactions with
// handler I/O and extra control constructs inside this opaque scope.
func localBody(p *gohandler.Package, h gohandler.Handler, lit *ast.FuncLit) bool {
	ok := true
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		if !ok {
			return false
		}
		switch x := n.(type) {
		case *ast.Ident:
			ok = !p.Same(x, h.Writer) && !p.Same(x, h.Request)
		case *ast.FuncLit, *ast.GoStmt, *ast.DeferStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.BranchStmt, *ast.LabeledStmt, *ast.SendStmt:
			ok = false
		case *ast.UnaryExpr:
			ok = x.Op != token.ARROW
		}
		return ok
	})
	return ok
}

func (ops Plan) calls(p *gohandler.Package, h gohandler.Handler, decl ast.Stmt, fn types.Object) bool {
	allowed := map[*ast.Ident]bool{}
	for _, s := range h.Body.List {
		assign, ok := s.(*ast.AssignStmt)
		if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 2 || len(assign.Rhs) != 1 {
			continue
		}
		c, ok := ast.Unparen(assign.Rhs[0]).(*ast.CallExpr)
		if !ok || len(c.Args) != 1 || c.Ellipsis.IsValid() || !p.Same(c.Fun, fn) {
			continue
		}
		value, ok := p.String(c.Args[0])
		if !ok || !utf8.ValidString(value) {
			return false
		}
		dest := func(expr ast.Expr) string {
			id, ok := expr.(*ast.Ident)
			if !ok || id.Name != "_" && p.Info.Defs[id] == nil {
				return ""
			}
			return id.Name
		}
		a, b := dest(assign.Lhs[0]), dest(assign.Lhs[1])
		if a == "" || b == "" || a == b {
			return false
		}
		ref := &Lookup{Declaration: p.Pos.PositionFor(decl.Pos(), false).String(), Argument: value, Value: a, Found: b}
		ops[s] = Operation{Kind: "lookup_value", Lookup: ref}
		allowed[ast.Unparen(c.Fun).(*ast.Ident)] = true
	}
	if len(allowed) == 0 {
		return false
	}
	ok := true
	ast.Inspect(h.Body, func(n ast.Node) bool {
		if id, isName := n.(*ast.Ident); isName && p.Info.Uses[id] == fn && !allowed[id] {
			ok = false
		}
		return ok
	})
	return ok
}
