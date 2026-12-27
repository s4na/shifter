package sqllinks

import (
	"go/ast"
	"go/token"

	"github.com/s4na/shifter/internal/sqllinks/catalog"
	"github.com/s4na/shifter/internal/sqllinks/row"
)

// A read can fill exactly one value/error hook. A record may also
// consume a previously checked path expression at the database call.
func (s *scanner) read(p callPath, c *ast.CallExpr, fn *ast.FuncDecl, op catalog.Operation, record *row.Result) (Read, bool) {
	db := s.db
	if p.helper != nil || p.hook.Kind != "nil" || op.Mode != "one" || len(db.ops[fn]) != 1 || fn.Recv == nil || fn.Type.TypeParams != nil || c.Ellipsis.IsValid() {
		return Read{}, false
	}
	if _, base := reference(c.Fun); base == nil {
		return Read{}, false
	}
	a, ok := s.parents[c].(*ast.AssignStmt)
	if !ok || a.Tok != token.DEFINE || len(a.Lhs) != 2 || len(a.Rhs) != 1 || position(s.GoPackage, a.Pos()) != p.hook.Key || position(s.GoPackage, a.End()) != p.hook.End {
		return Read{}, false
	}
	v, vok := a.Lhs[0].(*ast.Ident)
	e, eok := a.Lhs[1].(*ast.Ident)
	if !vok || !eok || v.Name == "_" || e.Name != p.hook.Result || v.Name == e.Name {
		return Read{}, false
	}
	typ, ok := db.Scalar(fn, op.Call)
	var columns []row.Destination
	if record != nil && len(record.Destinations) > 0 {
		columns = record.Destinations
		typ = "record"
	} else if !ok {
		return Read{}, false
	}
	custom, ok := db.Receiver(fn, op.Call)
	if !ok {
		return Read{}, false
	}
	if len(c.Args) == 0 || !s.context(c.Args[0]) {
		return Read{}, false
	}
	for _, arg := range c.Args[1:] {
		if _, id := reference(arg); id == nil && (len(columns) == 0 || !s.pathArgument(p, arg)) {
			return Read{}, false
		}
	}
	args, ok := db.BindTypes(fn, op.Call, len(c.Args))
	if !ok {
		return Read{}, false
	}
	return Read{Columns: columns, Binding: p.flow.Binding, Hook: p.hook.Key, Query: op.Name, Result: v.Name, Error: e.Name, Type: typ, Types: args, CustomReceiver: custom}, true
}

func (s *scanner) pathArgument(p callPath, x ast.Expr) bool {
	x = ast.Unparen(x)
	for _, entry := range s.paths {
		if entry.Binding == p.flow.Binding && entry.Hook == p.hook.Key && entry.Key == position(s.GoPackage, x.Pos()) && entry.End == position(s.GoPackage, x.End()) {
			return true
		}
	}
	return false
}

func (s *scanner) context(x ast.Expr) bool {
	c, ok := ast.Unparen(x).(*ast.CallExpr)
	if !ok || len(c.Args) != 0 {
		return false
	}
	sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Context" {
		return false
	}
	_, simple := ast.Unparen(sel.X).(*ast.Ident)
	return simple && s.Symbol(s.BaseType(sel.X), "net/http", "Request")
}
