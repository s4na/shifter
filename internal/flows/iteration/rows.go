package iteration

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/s4na/shifter/internal/routes/gohandler"
)

// Rows describes a complete loop that either records a set of keys or
// appends matching rows to a separate slice. All collections are supplied
// explicitly by a reviewed hook for the particular call site.
type Rows struct {
	KeyType string `json:"key_type"`
	Source  string `json:"source"`
	Members string `json:"members"`
	Field   string `json:"field"`
	Output  string `json:"output,omitempty"`
	Exclude bool   `json:"exclude,omitempty"`
}

// MatchRows needs the exact builtin append or an assignment of true. An
// extra statement, transformation or method call needs the general plan.
func MatchRows(p *gohandler.Package, loop *ast.RangeStmt, h *Header) *Rows {
	if h.Index != "_" || h.Value == "" || h.Value == "_" || len(loop.Body.List) != 1 {
		return nil
	}
	source, ok := ast.Unparen(loop.X).(*ast.Ident)
	if !ok {
		return nil
	}
	variable, ok := loop.Value.(*ast.Ident)
	if !ok || p.Info.Defs[variable] == nil {
		return nil
	}
	value := p.Info.Defs[variable]
	rows := &Rows{Source: source.Name}
	var lookup ast.Expr
	switch body := loop.Body.List[0].(type) {
	case *ast.AssignStmt:
		if !assignment(body) || !p.Same(body.Rhs[0], types.Universe.Lookup("true")) {
			return nil
		}
		lookup = body.Lhs[0]
	case *ast.IfStmt:
		if body.Init != nil || body.Else != nil || len(body.Body.List) != 1 {
			return nil
		}
		rows.Output = appendTarget(p, body.Body.List[0], value)
		if rows.Output == "" || rows.Output == rows.Source {
			return nil
		}
		lookup = ast.Unparen(body.Cond)
		if not, ok := lookup.(*ast.UnaryExpr); ok && not.Op == token.NOT {
			rows.Exclude = true
			lookup = not.X
		}
	default:
		return nil
	}
	index, ok := ast.Unparen(lookup).(*ast.IndexExpr)
	if !ok {
		return nil
	}
	members, ok := ast.Unparen(index.X).(*ast.Ident)
	if !ok || members.Name == rows.Output || members.Name == rows.Source {
		return nil
	}
	rows.KeyType = mapKey(p.Info.TypeOf(members))
	if rows.KeyType == "" {
		return nil
	}
	field, ok := ast.Unparen(index.Index).(*ast.SelectorExpr)
	if !ok || !p.Same(field.X, value) {
		return nil
	}
	rows.Members = members.Name
	rows.Field = field.Sel.Name
	return rows
}

func assignment(a *ast.AssignStmt) bool {
	return a.Tok == token.ASSIGN && len(a.Lhs) == 1 && len(a.Rhs) == 1
}

func mapKey(t types.Type) string {
	if t == nil {
		return ""
	}
	m, ok := t.Underlying().(*types.Map)
	if !ok || !types.Identical(m.Elem(), types.Typ[types.Bool]) {
		return ""
	}
	key, ok := m.Key().Underlying().(*types.Basic)
	if ok {
		switch key.Kind() {
		case types.String:
			return "string"
		case types.Int, types.Int64:
			return "integer"
		}
	}
	return ""
}

func appendTarget(p *gohandler.Package, stmt ast.Stmt, value types.Object) string {
	a, ok := stmt.(*ast.AssignStmt)
	if !ok || !assignment(a) {
		return ""
	}
	dest, ok := ast.Unparen(a.Lhs[0]).(*ast.Ident)
	if !ok {
		return ""
	}
	call, ok := ast.Unparen(a.Rhs[0]).(*ast.CallExpr)
	if !ok || !p.Same(call.Fun, types.Universe.Lookup("append")) || call.Ellipsis.IsValid() || len(call.Args) != 2 {
		return ""
	}
	if !p.Same(call.Args[0], p.Info.Uses[dest]) || !p.Same(call.Args[1], value) {
		return ""
	}
	return dest.Name
}
