package registration

import (
	"fmt"
	"go/ast"
	"go/token"
	"strings"
)

// Never serialize a function body or an arbitrary argument into the report.
func Target(pos *token.FileSet, x ast.Expr) string {
	switch e := ast.Unparen(x).(type) {
	case *ast.Ident:
		if e.Name != "nil" {
			return e.Name
		}
	case *ast.SelectorExpr:
		if name := Target(pos, e.X); name != "" {
			return name + "." + e.Sel.Name
		}
	case *ast.FuncLit:
		p := pos.PositionFor(e.Pos(), false)
		return fmt.Sprintf("func@%s:%d:%d", p.Filename, p.Line, p.Column)
	case *ast.CallExpr:
		var args []string
		for _, arg := range e.Args {
			name := Target(pos, arg)
			if name == "" {
				return ""
			}
			args = append(args, name)
		}
		if name := Target(pos, e.Fun); name != "" && !e.Ellipsis.IsValid() {
			return name + "(" + strings.Join(args, ", ") + ")"
		}
	}
	return ""
}
