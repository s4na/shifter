package binding

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/s4na/shifter/internal/source"
)

func scalarType(pkg *source.GoPackage, x ast.Expr) string {
	for _, name := range []string{"int64", "string"} {
		if pkg.Object(x) == types.Universe.Lookup(name) {
			return name
		}
	}
	return ""
}

// Scalar checks for var x T, err := query.Scan(&x), return x, err. Check objects,
// not just spelling, including the declared result types.
func (d *Index) Scalar(fn *ast.FuncDecl, query *ast.CallExpr) (string, bool) {
	if fn.Body == nil {
		return "", false
	}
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
	if !ok || scan.Sel.Name != "Scan" || ast.Unparen(scan.X) != query {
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

// BindTypes accepts a context and unique scalar parameters, in SQL order.
func (d *Index) BindTypes(fn *ast.FuncDecl, query *ast.CallExpr, n int) ([]string, bool) {
	params := d.Parameters(fn.Type)
	sel, ok := ast.Unparen(query.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "QueryRowContext" || query.Ellipsis.IsValid() || n < 1 || len(params) != n || len(query.Args) != n+1 {
		return nil, false
	}
	ctx := d.Object(query.Args[0])
	if params[ctx] != 1 || !d.Symbol(d.fields[ctx], "context", "Context") {
		return nil, false
	}
	used := map[types.Object]bool{ctx: true}
	typesInOrder := []string{}
	for _, arg := range query.Args[2:] {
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

// Receiver reports whether the database field has a custom type and
// whether its declaration supports the requested single-row read.
func (d *Index) Receiver(fn *ast.FuncDecl, c *ast.CallExpr) (custom, supported bool) {
	if fn.Recv == nil || len(fn.Recv.List) != 1 {
		return false, false
	}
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
					if len(field.Names) == 0 && pkg.Symbol(Indirect(field.Type), "database/sql", "DB") {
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
