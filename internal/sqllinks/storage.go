package sqllinks

import (
	"go/ast"
	"go/token"

	"github.com/s4na/shifter/internal/source"
	"github.com/s4na/shifter/internal/sqllinks/binding"
	"github.com/s4na/shifter/internal/sqllinks/catalog"
)

type method struct{ owner, name string }

type database struct {
	*binding.Index
	path  string
	funcs map[method]*ast.FuncDecl
	ops   map[*ast.FuncDecl][]catalog.Operation
}

func storage(pkg *source.GoPackage, path string, c catalog.Index) *database {
	d := &database{Index: binding.New(pkg), path: path, funcs: map[method]*ast.FuncDecl{}, ops: map[*ast.FuncDecl][]catalog.Operation{}}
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
				id, ok := binding.Indirect(fn.Recv.List[0].Type).(*ast.Ident)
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
				if op, ok := c.Find(pkg, call); ok {
					d.ops[fn] = append(d.ops[fn], op)
				}
			})
		}
	}
	return d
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

func (d *database) match(web *binding.Index, c *ast.CallExpr) (*ast.FuncDecl, bool) {
	sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil, false
	}
	k := method{name: sel.Sel.Name}
	if !web.Symbol(sel, d.path, k.name) {
		typ, ok := web.BaseType(sel.X).(*ast.SelectorExpr)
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
