// Package binding checks Go declarations and argument types for static SQL
// calls. It works from a single parsed package and needs no HTTP flow plan.
package binding

import (
	"go/ast"
	"go/types"

	"github.com/s4na/shifter/internal/source"
)

// Index keeps the syntax of declared types even for unresolved imports.
type Index struct {
	*source.GoPackage
	fields   map[types.Object]ast.Expr
	wrappers map[types.Object]bool
}

// New indexes fields, parameters and embedded database handles.
func New(pkg *source.GoPackage) *Index {
	return &Index{GoPackage: pkg, fields: fields(pkg), wrappers: wrappers(pkg)}
}

// BaseType returns the declared field or parameter type after removing
// parentheses and at most one pointer. An unknown declaration returns nil.
func (p *Index) BaseType(x ast.Expr) ast.Expr {
	return Indirect(p.fields[p.Object(x)])
}

// Indirect removes parentheses and one optional pointer.
func Indirect(x ast.Expr) ast.Expr {
	if ptr, ok := ast.Unparen(x).(*ast.StarExpr); ok {
		return ast.Unparen(ptr.X)
	}
	return ast.Unparen(x)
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

// Parameters maps declared parameters to their 1-based argument positions.
func (pkg *Index) Parameters(fn *ast.FuncType) map[types.Object]int {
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
