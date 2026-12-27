package row

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/source"
)

type Result struct {
	Layout
	Target string `json:"target"`
	Uses   []Use  `json:"uses"`
}

type Use struct {
	At     string `json:"at"`
	Hook   string `json:"hook,omitempty"`
	Member string `json:"member,omitempty"`
	Column int    `json:"column,omitempty"`
}

// Follow a newly declared local through lexical references only. Do not
// infer member values when the local is reassigned or its address escapes.
func References(pkg *source.GoPackage, body *ast.BlockStmt, a *ast.AssignStmt, hooks []flows.Hook, layout *Layout) *Result {
	if layout == nil || a == nil || a.Tok != token.DEFINE || len(a.Lhs) != 2 || len(a.Rhs) != 1 {
		return nil
	}
	name, ok := a.Lhs[0].(*ast.Ident)
	if !ok || name.Name == "_" {
		return nil
	}
	object := pkg.Info.Defs[name]
	if object == nil || modified(body, pkg, object) {
		return nil
	}
	columns := map[string]int{}
	for _, field := range layout.Columns {
		if field.Field == "" {
			continue
		}
		if _, seen := columns[field.Field]; seen {
			columns[field.Field] = 0
		} else {
			columns[field.Field] = field.Position
		}
	}
	out := Result{Layout: *layout, Target: name.Name, Uses: []Use{}}
	file := pkg.Pos.File(body.Pos())
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil || n.End() <= a.End() {
			return true
		}
		var id *ast.Ident
		member := ""
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.SelectorExpr:
			id, _ = ast.Unparen(x.X).(*ast.Ident)
			member = x.Sel.Name
		case *ast.Ident:
			id = x
		}
		if id == nil || pkg.Info.Uses[id] != object {
			return true
		}
		u := Use{At: pkg.Pos.PositionFor(id.Pos(), false).String(), Member: member, Column: columns[member]}
		for _, h := range hooks {
			start, end := source.Point(file, h.Key), source.Point(file, h.End)
			if start.IsValid() && id.Pos() >= start && id.End() <= end {
				u.Hook = h.Key
				break
			}
		}
		out.Uses = append(out.Uses, u)
		return false
	})
	return &out
}

func modified(body *ast.BlockStmt, pkg *source.GoPackage, target types.Object) bool {
	found := false
	check := func(x ast.Expr) {
		for {
			switch e := ast.Unparen(x).(type) {
			case *ast.SelectorExpr:
				x = e.X
			case *ast.StarExpr:
				x = e.X
			case *ast.IndexExpr:
				x = e.X
			default:
				if pkg.Object(x) == target {
					found = true
				}
				return
			}
		}
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, lhs := range x.Lhs {
				check(lhs)
			}
		case *ast.RangeStmt:
			if x.Tok == token.ASSIGN {
				check(x.Key)
				check(x.Value)
			}
		case *ast.IncDecStmt:
			check(x.X)
		case *ast.UnaryExpr:
			if x.Op == token.AND {
				check(x.X)
			}
		}
		return !found
	})
	return found
}
