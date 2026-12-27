// Package helper identifies self-contained functions in parsed local packages.
// It never loads imports or runs initialization code.
package helper

import (
	"errors"
	"go/ast"
	"go/types"
	"path"
	"strconv"
)

var unsupported = errors.New("expected an independent exported helper")

// Select returns the original file and function, with their identifier
// bindings intact. The compiler still checks the referenced operations.
// Call SafeInitialization separately before generating a complete program.
func Select(files []*ast.File, name string) (*ast.File, *ast.FuncDecl, error) {
	if !ast.IsExported(name) {
		return nil, nil, unsupported
	}
	var src *ast.File
	var fn *ast.FuncDecl
	names := make(map[string]bool)
	for _, file := range files {
		if file == nil || file.Scope == nil || file.Name.Name == "main" ||
			file.Name.Name != files[0].Name.Name {
			return nil, nil, unsupported
		}
		for key := range file.Scope.Objects {
			names[key] = true
		}
		for _, decl := range file.Decls {
			f, ok := decl.(*ast.FuncDecl)
			if !ok || f.Recv != nil || f.Name.Name != name {
				continue
			}
			if fn != nil || f.Body == nil || f.Type.TypeParams != nil {
				return nil, nil, unsupported
			}
			src, fn = file, f
		}
	}
	if fn == nil || !independent(src, fn, names) {
		return nil, nil, unsupported
	}
	return src, fn, nil
}

// Only a selector's qualifier may refer to an import. Other names must
// resolve to declarations inside the function or to the Go universe.
// A declaration in a sibling file may shadow a predeclared name even
// though the single-file parser has left its references unresolved.
func independent(file *ast.File, fn *ast.FuncDecl, globals map[string]bool) bool {
	imports := map[string]string{}
	for _, spec := range file.Imports {
		full, err := strconv.Unquote(spec.Path.Value)
		if err != nil || full == "" {
			return false
		}
		name := path.Base(full)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name == "_" {
			continue
		}
		if name == "." || imports[name] != "" {
			return false
		}
		imports[name] = full
	}
	skip := map[*ast.Ident]bool{fn.Name: true}
	for node := range ast.Preorder(fn) {
		switch n := node.(type) {
		case *ast.SelectorExpr:
			id, ok := n.X.(*ast.Ident)
			if !ok || id.Obj != nil || globals[id.Name] || !operation(imports[id.Name], n.Sel.Name) {
				return false
			}
			skip[id], skip[n.Sel] = true, true
		case *ast.Ident:
			if skip[n] || n.Name == "_" {
				continue
			}
			if n.Obj != nil {
				if n.Obj.Pos() <= fn.Name.Pos() || n.Obj.Pos() >= fn.End() ||
					n.Obj.Kind != ast.Var && n.Obj.Kind != ast.Con {
					return false
				}
			} else if imports[n.Name] != "" || globals[n.Name] || !predeclared(n.Name) {
				return false
			}
		case *ast.AssignStmt:
			for _, dst := range n.Lhs {
				if !localTarget(dst) {
					return false
				}
			}
		case *ast.IncDecStmt:
			if !localTarget(n.X) {
				return false
			}
		case *ast.RangeStmt:
			if !localTarget(n.Key) || !localTarget(n.Value) {
				return false
			}
		case *ast.FuncType:
			if n != fn.Type {
				return false
			}
		case *ast.GoStmt, *ast.DeferStmt, *ast.SendStmt, *ast.ChanType, *ast.FuncLit:
			return false
		}
	}
	return true
}

// A write through a map, index or pointer can affect a caller's storage.
// Even a local variable can refer to an argument's backing array.
func localTarget(x ast.Expr) bool {
	if x == nil {
		return true
	}
	id, ok := ast.Unparen(x).(*ast.Ident)
	return ok && (id.Name == "_" || id.Obj != nil && id.Obj.Kind == ast.Var)
}

func predeclared(name string) bool {
	switch types.Universe.Lookup(name).(type) {
	case *types.TypeName, *types.Const, *types.Nil:
		return true
	case *types.Builtin:
		switch name {
		case "len", "cap", "make", "new", "min", "max":
			return true
		}
	}
	return false
}
