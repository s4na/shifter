// Package linker binds direct package calls in a private AST. It only
// follows explicitly selected local sources, never a Go installation.
package linker

import (
	"go/ast"
	"go/token"
	"go/types"
	"path"
	"strconv"

	"github.com/s4na/shifter/internal/gorails/helper"
	"github.com/s4na/shifter/internal/gorails/module"
)

const maxPackages = 16
const maxSymbols = 256

type Plan struct {
	Files []*ast.File
	Calls map[*ast.CallExpr]*ast.FuncDecl
	// Unsafe counts dependency issues that block strict generation.
	// Even unused imports can have initialization effects.
	Unsafe int
}

type dependency struct {
	files   []*ast.File
	symbols map[string]*ast.FuncDecl
}

type binder struct {
	src      *module.Module
	pos      *token.FileSet
	packages map[string]*dependency
	symbols  int
	plan     Plan
}

// Bind consumes the entry AST. Discover registrations before calling Bind.
// Each imported function has a synthetic name outside Go's identifier space.
// A failed selection leaves the original qualified expression for the
// compiler to reject if it is reachable.
func Bind(pos *token.FileSet, files []*ast.File, src *module.Module) Plan {
	b := binder{src: src, pos: pos, packages: map[string]*dependency{}, plan: Plan{Files: files, Calls: map[*ast.CallExpr]*ast.FuncDecl{}}}
	if src == nil {
		return b.plan
	}
	// A predeclared type or builtin inside a helper must not bind to
	// another declaration in the entry package.
	for _, file := range files {
		for name := range file.Scope.Objects {
			if types.Universe.Lookup(name) != nil {
				b.plan.Unsafe++
				return b.plan
			}
		}
	}
	for _, file := range files {
		if !helper.InertDeclarations(file) {
			b.plan.Unsafe++
		}
		b.link(file)
	}
	return b.plan
}

func (b *binder) load(full string) *dependency {
	if dep, ok := b.packages[full]; ok {
		return dep
	}
	if len(b.packages) >= maxPackages {
		b.plan.Unsafe++
		return nil
	}
	files, err := b.src.Files(b.pos, full)
	if err != nil || len(files) == 0 {
		b.plan.Unsafe++
		b.packages[full] = nil
		return nil
	}
	if !helper.SafeInitialization(files) {
		b.plan.Unsafe++
	}
	dep := &dependency{files: files, symbols: map[string]*ast.FuncDecl{}}
	b.packages[full] = dep
	return dep
}

func (b *binder) link(file *ast.File) {
	imports := map[string]*dependency{}
	declared := map[string]bool{}
	for _, spec := range file.Imports {
		full, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			b.plan.Unsafe++
			return
		}
		name := path.Base(full)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name != "_" && declared[name] {
			b.plan.Unsafe++
			return
		}
		declared[name] = true
		if !b.src.Local(full) {
			continue
		}
		// An unlinked symbol must never fall back to a built-in adapter
		// just because a local package happens to have the same import path.
		spec.Path.Value = strconv.Quote("@local/" + full)
		dep := b.load(full)
		if dep == nil {
			continue
		}
		if spec.Name == nil && name != dep.files[0].Name.Name || name == "." || name == "_" {
			b.plan.Unsafe++
			continue
		}
		imports[name] = dep
	}
	if len(imports) == 0 {
		return
	}
	for node := range ast.Preorder(file) {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			continue
		}
		sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
		if !ok {
			continue
		}
		id, ok := ast.Unparen(sel.X).(*ast.Ident)
		if !ok || id.Obj != nil || imports[id.Name] == nil {
			continue
		}
		fn := b.resolve(imports[id.Name], sel.Sel.Name)
		if fn == nil {
			continue
		}
		b.plan.Calls[call] = fn
		call.Fun = &ast.Ident{NamePos: sel.Pos(), Name: fn.Name.Name}
	}
}

func (b *binder) resolve(dep *dependency, name string) *ast.FuncDecl {
	if fn, seen := dep.symbols[name]; seen {
		return fn
	}
	if b.symbols >= maxSymbols {
		return nil
	}
	b.symbols++
	file, fn, err := helper.Select(dep.files, name)
	if err != nil {
		dep.symbols[name] = nil
		return nil
	}
	copyFn := *fn
	copyFn.Name = &ast.Ident{NamePos: fn.Name.Pos(), Name: "@helper" + strconv.Itoa(b.symbols)}
	// Imports are file scoped. Do not introduce the dependency's other
	// declarations into the entry namespace.
	selected := &ast.File{Name: b.plan.Files[0].Name, Scope: file.Scope, Imports: file.Imports,
		Unresolved: file.Unresolved, Decls: []ast.Decl{&copyFn}}
	b.plan.Files = append(b.plan.Files, selected)
	dep.symbols[name] = &copyFn
	return &copyFn
}
