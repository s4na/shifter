// Package targets links registration expressions to local Go declarations.
package targets

import (
	"go/ast"
	"go/types"
)

// Resolve returns the directly referenced declarations for each registration,
// in expression order. A partial list may expose failures but cannot establish
// that the handler is complete. An unknown wrapper can have known arguments.
func Resolve(files []*ast.File, info *types.Info, handlers []ast.Expr) [][]*ast.FuncDecl {
	index := resolver{info, map[*types.Func]*ast.FuncDecl{}, map[*ast.FuncLit]*ast.FuncDecl{}}
	for _, file := range files {
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if obj, ok := info.Defs[fn.Name].(*types.Func); ok {
				index.decls[obj] = fn
			}
		}
	}
	groups := make([][]*ast.FuncDecl, len(handlers))
	for i, handler := range handlers {
		seen := map[*ast.FuncDecl]bool{}
		index.visit(handler, func(fn *ast.FuncDecl) {
			if fn != nil && !seen[fn] {
				groups[i] = append(groups[i], fn)
				seen[fn] = true
			}
		})
	}
	return groups
}

type resolver struct {
	info     *types.Info
	decls    map[*types.Func]*ast.FuncDecl
	literals map[*ast.FuncLit]*ast.FuncDecl
}

// Follow the same expression shapes as route discovery. Walking the entire
// subtree would also pick up unrelated calls in a handler's body.
func (r *resolver) visit(expr ast.Expr, add func(*ast.FuncDecl)) {
	var obj types.Object
	switch x := ast.Unparen(expr).(type) {
	case *ast.Ident:
		obj = r.info.Uses[x]
	case *ast.SelectorExpr:
		if selection := r.info.Selections[x]; selection != nil {
			obj = selection.Obj()
		} else {
			obj = r.info.Uses[x.Sel]
		}
	case *ast.CallExpr:
		r.visit(x.Fun, add)
		for _, arg := range x.Args {
			r.visit(arg, add)
		}
	case *ast.FuncLit:
		if _, known := r.literals[x]; !known {
			r.literals[x] = r.standalone(x)
		}
		add(r.literals[x])
	}
	if fn, ok := obj.(*types.Func); ok {
		add(r.decls[fn.Origin()])
	}
}

// An isolated emitter cannot reconstruct captured locals. Keep those literals
// unresolved, and retain the original positions and objects for the others.
func (r *resolver) standalone(lit *ast.FuncLit) *ast.FuncDecl {
	for n := range ast.Preorder(lit) {
		id, ok := n.(*ast.Ident)
		if !ok {
			continue
		}
		obj := r.info.Uses[id]
		if obj == nil || obj.Parent() == nil || obj.Pkg() == nil || obj.Parent() == obj.Pkg().Scope() {
			continue
		}
		if _, imported := obj.(*types.PkgName); !imported && (obj.Pos() < lit.Pos() || obj.Pos() >= lit.End()) {
			return nil
		}
	}
	// A nil name lets the checker distinguish a literal from a named function.
	return &ast.FuncDecl{Type: lit.Type, Body: lit.Body}
}
