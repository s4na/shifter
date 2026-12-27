package sqllinks

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/s4na/shifter/internal/source"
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
	typ, ok := db.scalar(fn, op)
	var columns []row.Destination
	if record != nil && len(record.Destinations) > 0 {
		columns = record.Destinations
		typ = "record"
	} else if !ok {
		return Read{}, false
	}
	custom, ok := db.receiver(fn, op.Call)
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
	args, ok := db.binds(fn, op, len(c.Args))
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
	return simple && s.Symbol(indirect(s.fields[s.Object(sel.X)]), "net/http", "Request")
}

func scalarType(pkg *source.GoPackage, x ast.Expr) string {
	for _, name := range []string{"int64", "string"} {
		if pkg.Object(x) == types.Universe.Lookup(name) {
			return name
		}
	}
	return ""
}

// Require var x T, err := query.Scan(&x), return x, err. Check objects,
// not just spelling, including the declared result types.
func (d *database) scalar(fn *ast.FuncDecl, op catalog.Operation) (string, bool) {
	list := fn.Body.List
	if len(list) != 3 || fn.Type.Results == nil || len(fn.Type.Results.List) != 2 {
		return "", false
	}
	v, ok := list[0].(*ast.DeclStmt)
	if !ok {
		return "", false
	}
	decl, ok := v.Decl.(*ast.GenDecl)
	if !ok || decl.Tok != token.VAR || len(decl.Specs) != 1 {
		return "", false
	}
	x, ok := decl.Specs[0].(*ast.ValueSpec)
	if !ok || len(x.Names) != 1 || len(x.Values) != 0 {
		return "", false
	}
	typ := scalarType(d.GoPackage, x.Type)
	results := fn.Type.Results.List
	if typ == "" || scalarType(d.GoPackage, results[0].Type) != typ || d.Object(results[1].Type) != types.Universe.Lookup("error") {
		return "", false
	}
	assign, ok := list[1].(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return "", false
	}
	errID, ok := assign.Lhs[0].(*ast.Ident)
	if !ok || errID.Name == "_" {
		return "", false
	}
	call, ok := ast.Unparen(assign.Rhs[0]).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || call.Ellipsis.IsValid() {
		return "", false
	}
	scan, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || scan.Sel.Name != "Scan" || ast.Unparen(scan.X) != op.Call {
		return "", false
	}
	addr, ok := ast.Unparen(call.Args[0]).(*ast.UnaryExpr)
	id := d.Info.Defs[x.Names[0]]
	if !ok || addr.Op != token.AND || id == nil || d.Object(addr.X) != id {
		return "", false
	}
	ret, ok := list[2].(*ast.ReturnStmt)
	return typ, ok && len(ret.Results) == 2 && d.Object(ret.Results[0]) == id && d.Info.Defs[errID] != nil && d.Object(ret.Results[1]) == d.Info.Defs[errID]
}

func (d *database) binds(fn *ast.FuncDecl, op catalog.Operation, n int) ([]string, bool) {
	params := parameters(d.GoPackage, fn.Type)
	if len(params) != n || n != len(op.Args)+1 || len(op.Call.Args) != n+1 {
		return nil, false
	}
	ctx := d.Object(op.Call.Args[0])
	if params[ctx] != 1 || !d.Symbol(d.fields[ctx], "context", "Context") {
		return nil, false
	}
	used := map[types.Object]bool{ctx: true}
	typesInOrder := []string{}
	for _, arg := range op.Args {
		o := d.Object(arg)
		typ := scalarType(d.GoPackage, d.fields[o])
		if params[o] == 0 || used[o] || typ == "" {
			return nil, false
		}
		used[o] = true
		typesInOrder = append(typesInOrder, typ)
	}
	return typesInOrder, true
}

func (d *database) receiver(fn *ast.FuncDecl, c *ast.CallExpr) (bool, bool) {
	sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "QueryRowContext" || len(fn.Recv.List[0].Names) != 1 {
		return false, false
	}
	field, ok := ast.Unparen(sel.X).(*ast.SelectorExpr)
	obj := d.Info.Defs[fn.Recv.List[0].Names[0]]
	if !ok || obj == nil || d.Object(field.X) != obj {
		return false, false
	}
	ptr, ok := ast.Unparen(d.fields[d.Object(field)]).(*ast.StarExpr)
	if !ok {
		return false, false
	}
	if d.Symbol(ptr.X, "database/sql", "DB") {
		return false, true
	}
	return true, d.wrappers[d.Object(ptr.X)]
}

// An embedded database can override QueryRowContext. The caller must
// explicitly implement the receiver's behavior, even for an embedded DB.
func wrappers(pkg *source.GoPackage) map[types.Object]bool {
	out := map[types.Object]bool{}
	for _, file := range pkg.Files {
		for _, item := range file.Decls {
			g, ok := item.(*ast.GenDecl)
			if !ok || g.Tok != token.TYPE {
				continue
			}
			for _, spec := range g.Specs {
				t, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				st, ok := t.Type.(*ast.StructType)
				if !ok {
					continue
				}
				for _, field := range st.Fields.List {
					if len(field.Names) == 0 && pkg.Symbol(indirect(field.Type), "database/sql", "DB") {
						if obj := pkg.Info.Defs[t.Name]; obj != nil {
							out[obj] = true
						}
					}
				}
			}
		}
	}
	return out
}
