package responses

import (
	"go/ast"
	"go/types"

	"github.com/s4na/shifter/internal/routes/gohandler"
)

// A check can write a refusal without touching the response on success.
// Allow one direct use of the writer, in a call followed immediately by
// return false in the same block. No nested returns or deferred changes.
func (s *scanner) writesOnlyOnRefusal(h gohandler.Handler, branch *ast.IfStmt) bool {
	fn, _ := s.EarlyReturn(h, branch)
	if fn == nil || len(fn.Type.Results.List[0].Names) != 0 {
		return false
	}
	names := fn.Type.Params.List[0].Names
	if len(names) != 1 || names[0].Name == "_" {
		return false
	}
	writer := s.Info.Defs[names[0]]
	if writer == nil {
		return false
	}
	uses := 0
	valid, found := true, false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.FuncLit, *ast.DeferStmt, *ast.GoStmt, *ast.LabeledStmt, *ast.BranchStmt:
			valid = false
		case *ast.Ident:
			if s.Info.Uses[node] == writer {
				uses++
			}
		case *ast.BlockStmt:
			found = found || s.refusalCall(node, writer)
		}
		return valid && uses <= 1
	})
	return valid && uses == 1 && found
}

func (s *scanner) refusalCall(block *ast.BlockStmt, writer types.Object) bool {
	for i, stmt := range block.List {
		ret, ok := stmt.(*ast.ReturnStmt)
		if !ok || i == 0 || len(ret.Results) != 1 || !s.Same(ret.Results[0], types.Universe.Lookup("false")) {
			continue
		}
		c := callOf(block.List[i-1])
		if c == nil {
			continue
		}
		if sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr); ok && s.Same(sel.X, writer) {
			return true
		}
		for _, arg := range c.Args {
			if s.Same(arg, writer) {
				return true
			}
		}
	}
	return false
}
