package sqllinks

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"github.com/s4na/shifter/internal/source"
	"github.com/s4na/shifter/internal/sqllinks/catalog"
)

func (s *scanner) describe(c *ast.CallExpr, pkg *source.GoPackage, fn *ast.FuncDecl) Call {
	entry := Call{At: position(s.GoPackage, c.Pos()), Definition: position(pkg, fn.Pos())}
	if a, ok := s.parents[c].(*ast.AssignStmt); ok && len(a.Rhs) == 1 {
		for _, v := range a.Lhs {
			name, _ := reference(v)
			if name == "" {
				name = "?"
			}
			entry.Results = append(entry.Results, name)
		}
	}
	return entry
}

// Keep simple identifier paths for review. Never serialize an arbitrary
// source expression or substitute its value into executable code.
func reference(x ast.Expr) (string, *ast.Ident) {
	var suffix string
	for {
		switch v := ast.Unparen(x).(type) {
		case *ast.Ident:
			return v.Name + suffix, v
		case *ast.SelectorExpr:
			suffix = "." + v.Sel.Name + suffix
			x = v.X
		default:
			return "", nil
		}
	}
}

func (s *scanner) inputs(p callPath, c *ast.CallExpr, fn *ast.FuncDecl, op catalog.Operation) []Input {
	params := parameters(s.db.GoPackage, fn.Type)
	var local map[types.Object]int
	args := p.top.Args
	if p.helper != nil {
		local = parameters(s.GoPackage, p.helper.Type)
		// T.Method(t, arg) supplies the receiver as a positional
		// argument. t.Method(arg) supplies it through the selector.
		sel, ok := ast.Unparen(p.top.Fun).(*ast.SelectorExpr)
		if ok && p.helper.Recv != nil && s.Info.Types[sel.X].IsType() && len(args) > 0 {
			args = args[1:]
		}
	}
	out := make([]Input, len(op.Args))
	for i, arg := range op.Args {
		out[i] = Input{Scope: "database", From: "?"}
		id, ok := ast.Unparen(arg).(*ast.Ident)
		if !ok {
			continue
		}
		idx := params[s.db.Object(id)]
		if idx == 0 || idx > len(c.Args) || c.Ellipsis.IsValid() || changed(s.db.GoPackage, fn, s.db.Object(id)) {
			continue
		}
		source, base := reference(c.Args[idx-1])
		out[i] = Input{Parameter: idx, Scope: "handler", From: source}
		if p.helper != nil {
			out[i].Scope = "helper"
			if base != nil {
				j := local[s.Object(base)]
				if j > 0 && j <= len(args) && !p.top.Ellipsis.IsValid() && !changed(s.GoPackage, p.helper, s.Object(base)) {
					from, _ := reference(args[j-1])
					if from != "" {
						out[i].Scope = "handler"
						out[i].From = from + strings.TrimPrefix(source, base.Name)
					}
				}
			}
		}
		if out[i].From == "" {
			out[i].From = "?"
		}
	}
	return out
}

// A parameter whose value can change is no longer a direct forwarding
// of its caller's input. Leave that calculation in the original scope.
func changed(pkg *source.GoPackage, fn *ast.FuncDecl, obj types.Object) bool {
	found := false
	check := func(x ast.Expr) {
		_, id := reference(x)
		if id != nil && pkg.Object(id) == obj {
			found = true
		}
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, lhs := range x.Lhs {
				check(lhs)
			}
		case *ast.IncDecStmt:
			check(x.X)
		case *ast.UnaryExpr:
			if x.Op == token.AND {
				check(x.X)
			}
		case *ast.RangeStmt:
			if x.Tok == token.ASSIGN {
				check(x.Key)
				check(x.Value)
			}
		}
		return !found
	})
	return found
}
