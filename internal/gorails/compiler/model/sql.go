package model

import (
	"go/ast"
	"go/token"
	"slices"
	"strings"
)

// CheckSQL permits a fixed statement assembled from literals and constants.
// Only the number of placeholders may depend on input. Disallow a method
// value capture because its eventual arguments would not be visible here.
func (p *Program) CheckSQL(sel *ast.SelectorExpr, args []ast.Expr) {
	name := strings.TrimSuffix(sel.Sel.Name, "Context")
	if name != "Exec" && name != "Query" && name != "QueryRow" {
		return
	}
	i := 0
	if name != sel.Sel.Name {
		i++
	}
	if len(args) <= i || !p.statement(args[i], map[*ast.ValueSpec]bool{}) {
		p.Reject(sel, "expected a static SQL statement")
	}
}

func (p *Program) statement(e ast.Expr, stack map[*ast.ValueSpec]bool) bool {
	switch n := ast.Unparen(e).(type) {
	case *ast.BasicLit:
		return n.Kind == token.STRING
	case *ast.BinaryExpr:
		return n.Op == token.ADD && p.statement(n.X, stack) && p.statement(n.Y, stack)
	case *ast.Ident:
		var spec *ast.ValueSpec
		if n.Obj != nil && n.Obj.Kind == ast.Con {
			spec, _ = n.Obj.Decl.(*ast.ValueSpec)
		} else if !p.Local(n) {
			spec = p.Values[n.Name]
		}
		if spec == nil || stack[spec] || len(spec.Names) != len(spec.Values) {
			return false
		}
		i := slices.IndexFunc(spec.Names, func(id *ast.Ident) bool { return id.Name == n.Name && id.Obj != nil && id.Obj.Kind == ast.Con })
		if i < 0 {
			return false
		}
		stack[spec] = true
		defer delete(stack, spec)
		return p.statement(spec.Values[i], stack)
	case *ast.CallExpr:
		fun, ok := n.Fun.(*ast.SelectorExpr)
		if !ok || fun.Sel.Name != "Repeat" || p.Package(fun.X, false) != "strings" || len(n.Args) != 2 {
			return false
		}
		part, ok := n.Args[0].(*ast.BasicLit)
		if !ok || part.Kind != token.STRING {
			return false
		}
		s := strings.ReplaceAll(text(part.Value), " ", "")
		return s == "?" || s == ",?" || s == "?,"
	}
	return false
}
