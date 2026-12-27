package pathinputs

import (
	"go/ast"

	"github.com/s4na/shifter/internal/flows"
)

// Only split when the next assignment consumes the local as a direct
// argument. Never absorb work before, between or after the assignments.
func (s scanner) separate(a *ast.AssignStmt, parent ast.Node, hook flows.Hook) bool {
	block, ok := parent.(*ast.BlockStmt)
	id, local := a.Lhs[0].(*ast.Ident)
	if !ok || !local || id.Name == "_" {
		return false
	}
	for i, stmt := range block.List {
		if stmt != a || i+1 == len(block.List) {
			continue
		}
		next := block.List[i+1]
		if branch, ok := next.(*ast.IfStmt); ok {
			next = branch.Init
		}
		assign, ok := next.(*ast.AssignStmt)
		if !ok || s.at(assign.End()) != hook.End || len(assign.Rhs) != 1 {
			return false
		}
		call, ok := ast.Unparen(assign.Rhs[0]).(*ast.CallExpr)
		if !ok {
			return false
		}
		obj := s.Info.Defs[id]
		for _, arg := range call.Args {
			if s.Same(arg, obj) {
				return s.flow.SplitInput(hook.Key, s.at(a.End()), s.at(assign.Pos()), id.Name)
			}
		}
	}
	return false
}
