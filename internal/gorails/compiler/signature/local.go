// Package signature follows Go function values through local declarations.
package signature

import "go/ast"

// Source finds the declared type or initializer of a local function value.
// Follow identifier aliases by object identity so shadowing is respected.
// A single call on the right of a multi-assignment is not an alias.
func Source(id *ast.Ident) ast.Expr {
	seen := make(map[*ast.Object]bool)
	var expr ast.Expr = id
	for {
		expr = ast.Unparen(expr)
		ref, ok := expr.(*ast.Ident)
		if !ok || ref.Obj == nil {
			return expr
		}
		if seen[ref.Obj] {
			return nil
		}
		seen[ref.Obj] = true
		switch decl := ref.Obj.Decl.(type) {
		case *ast.Field:
			return ast.Unparen(decl.Type)
		case *ast.ValueSpec:
			if decl.Type != nil {
				return ast.Unparen(decl.Type)
			}
			expr = nil
			if len(decl.Values) == len(decl.Names) {
				for i, name := range decl.Names {
					if name.Obj == ref.Obj {
						expr = decl.Values[i]
					}
				}
			}
		case *ast.AssignStmt:
			expr = nil
			if len(decl.Lhs) == len(decl.Rhs) {
				for i, lhs := range decl.Lhs {
					if name, ok := lhs.(*ast.Ident); ok && name.Obj == ref.Obj {
						expr = decl.Rhs[i]
					}
				}
			}
		default:
			return expr
		}
	}
}
