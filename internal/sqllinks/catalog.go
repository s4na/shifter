package sqllinks

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strings"

	"github.com/s4na/shifter/internal/layers"
	"github.com/s4na/shifter/internal/mutations"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/source"
)

type key struct {
	file string
	line int
	sql  string
}

type statement struct {
	layer, name, mode string
	count             int
}

type catalog map[key]statement

// Use names assigned by the existing parts, including disambiguating
// suffixes. Two statements with indistinguishable locations stay unlinked.
func statements(parts map[string]layers.Inspection) (catalog, bool) {
	q, qok := parts["queries"].Report.(queries.Report)
	m, mok := parts["mutations"].Report.(mutations.Report)
	if !qok || !mok {
		return nil, false
	}
	out := catalog{}
	add := func(k key, s statement) {
		if _, exists := out[k]; exists {
			s = statement{}
		}
		out[k] = s
	}
	for _, row := range q.Queries {
		mode := "many"
		if row.Single {
			mode = "one"
		}
		add(key{row.File, row.Line, row.SQL}, statement{"queries", row.Name, mode, len(row.Args)})
	}
	for _, row := range m.Mutations {
		add(key{row.File, row.Line, row.SQL}, statement{"mutations", row.Name, "write", len(row.Args)})
	}
	return out, true
}

type operation struct {
	statement
	call *ast.CallExpr
	args []ast.Expr
}

func (c catalog) find(db *source.GoPackage, x *ast.CallExpr) (operation, bool) {
	sel, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr)
	if !ok || x.Ellipsis.IsValid() {
		return operation{}, false
	}
	method := sel.Sel.Name
	mode := ""
	switch method {
	case "Query", "QueryContext":
		mode = "many"
	case "QueryRow", "QueryRowContext":
		mode = "one"
	case "Exec", "ExecContext":
		mode = "write"
	default:
		return operation{}, false
	}
	i := 0
	if strings.HasSuffix(method, "Context") {
		i++
	}
	if len(x.Args) <= i {
		return operation{}, false
	}
	v := db.Info.Types[x.Args[i]].Value
	if v == nil || v.Kind() != constant.String {
		return operation{}, false
	}
	p := db.Pos.PositionFor(sel.Pos(), false)
	s := c[key{p.Filename, p.Line, constant.StringVal(v)}]
	if s.mode != mode || s.count != len(x.Args)-i-1 {
		return operation{}, false
	}
	return operation{s, x, x.Args[i+1:]}, true
}

type method struct{ owner, name string }

type database struct {
	fields   map[types.Object]ast.Expr
	wrappers map[types.Object]bool
	*source.GoPackage
	path  string
	funcs map[method]*ast.FuncDecl
	ops   map[*ast.FuncDecl][]operation
}

func storage(pkg *source.GoPackage, path string, c catalog) *database {
	d := &database{fields: fields(pkg), wrappers: wrappers(pkg), GoPackage: pkg, path: path, funcs: map[method]*ast.FuncDecl{}, ops: map[*ast.FuncDecl][]operation{}}
	for _, file := range pkg.Files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !fn.Name.IsExported() || fn.Body == nil {
				continue
			}
			k := method{name: fn.Name.Name}
			if fn.Recv != nil {
				if len(fn.Recv.List) != 1 {
					continue
				}
				id, ok := indirect(fn.Recv.List[0].Type).(*ast.Ident)
				if !ok {
					continue
				}
				k.owner = id.Name
			}
			if _, exists := d.funcs[k]; exists {
				d.funcs[k] = nil
				continue
			}
			d.funcs[k] = fn
			visitCalls(fn.Body, func(call *ast.CallExpr) {
				if op, ok := c.find(pkg, call); ok {
					d.ops[fn] = append(d.ops[fn], op)
				}
			})
		}
	}
	return d
}

func indirect(x ast.Expr) ast.Expr {
	if ptr, ok := ast.Unparen(x).(*ast.StarExpr); ok {
		return ast.Unparen(ptr.X)
	}
	return ast.Unparen(x)
}

func visitCalls(body *ast.BlockStmt, visit func(*ast.CallExpr)) {
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			visit(x)
		}
		return true
	})
}

func fields(pkg *source.GoPackage) map[types.Object]ast.Expr {
	out := map[types.Object]ast.Expr{}
	for _, file := range pkg.Files {
		ast.Inspect(file, func(n ast.Node) bool {
			if f, ok := n.(*ast.Field); ok {
				for _, id := range f.Names {
					if obj := pkg.Info.Defs[id]; obj != nil {
						out[obj] = f.Type
					}
				}
			}
			return true
		})
	}
	return out
}

func parameters(pkg *source.GoPackage, fn *ast.FuncType) map[types.Object]int {
	out := map[types.Object]int{}
	pos := 0
	for _, field := range fn.Params.List {
		if len(field.Names) == 0 {
			pos++
		}
		for _, id := range field.Names {
			pos++
			if o := pkg.Info.Defs[id]; o != nil && id.Name != "_" {
				out[o] = pos
			}
		}
	}
	return out
}

func (d *database) match(web *source.GoPackage, declared map[types.Object]ast.Expr, c *ast.CallExpr) (*ast.FuncDecl, bool) {
	sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil, false
	}
	k := method{name: sel.Sel.Name}
	if !web.Symbol(sel, d.path, k.name) {
		typ, ok := indirect(declared[web.Object(sel.X)]).(*ast.SelectorExpr)
		if !ok || !web.Symbol(typ, d.path, typ.Sel.Name) {
			return nil, false
		}
		k.owner = typ.Sel.Name
	}
	return d.funcs[k], true
}

func position(pkg *source.GoPackage, pos token.Pos) string {
	return pkg.Pos.PositionFor(pos, false).String()
}
