// Package control recognizes complete statement shapes with local scopes
// that cannot be split into independent straight-line hooks.
package control

import (
	"go/ast"
	"go/types"

	"github.com/s4na/shifter/internal/routes/gohandler"
)

type Operation struct {
	Kind   string
	Lookup *Lookup
	Cancel *ast.ReturnStmt
}

type Plan map[ast.Stmt]Operation

// Inspect accepts only recognized control statements. Skipping a subtree
// is safe only after all of its effects are covered by one operation.
func Inspect(p *gohandler.Package, h gohandler.Handler) (Plan, bool) {
	ops := Plan{}
	if !ops.locals(p, h) {
		return nil, false
	}
	for _, stmt := range h.Body.List {
		if loop, ok := stmt.(*ast.ForStmt); ok && digits(p, loop) {
			ops[loop] = Operation{Kind: "digits"}
		}
	}
	ok := true
	ast.Inspect(h.Body, func(n ast.Node) bool {
		if !ok {
			return false
		}
		switch x := n.(type) {
		case *ast.AssignStmt:
			return ops[x].Kind != "lookup"
		case *ast.ForStmt:
			if ops[x].Kind == "digits" {
				return false
			}
			if !cursor(p, h, x) {
				ok = false
				return false
			}
			ops[x] = Operation{Kind: "cursor"}
			// A cursor covers only the condition. Validate its body too.
		case *ast.IncDecStmt:
			// An update remains in the current opaque hook. Do not assume
			// the effects of indexing, dereferencing or a global counter.
			v, local := p.Object(x.X).(*types.Var)
			ok = local && p.Same(x.X, v) && v.Pos() > h.Body.Pos() && v.Pos() < x.Pos()
		case *ast.DeferStmt:
			ok = p.LocalCleanup(h.Body, x.Call)
		case *ast.SelectStmt:
			ret := acquire(p, h, x)
			ok = ret != nil
			ops[x] = Operation{Kind: "acquire", Cancel: ret}
			return false
		case *ast.FuncLit, *ast.GoStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.BranchStmt, *ast.LabeledStmt,
			*ast.SendStmt:
			ok = false
		}
		return ok
	})
	return ops, ok
}
