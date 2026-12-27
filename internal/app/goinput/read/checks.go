package read

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/goinput/binding"
	"github.com/s4na/shifter/internal/app/goinput/reply"
)

// Keep error checks in source order, separately from SQL's bind order.
// All remaining statements still have to match the complete read grammar.
func (u *reader) checks(ep *endpoint.Spec, h binding.Handler) []ast.Stmt {
	body := h.Body.List
	u.parsed = map[types.Object]string{}
	u.errors = map[types.Object]bool{}
	for len(body) >= 2 {
		a := binding.Assign(body[0], token.DEFINE, 2)
		if a == nil {
			break
		}
		parse := binding.Call(a.Rhs[0], 3)
		if parse == nil || !u.Symbol(parse.Fun, "strconv", "ParseInt") {
			break
		}
		value, ok := a.Lhs[0].(*ast.Ident)
		if !ok || value.Name == "_" || u.Info.Defs[value] == nil {
			return nil
		}
		id, ok := a.Lhs[1].(*ast.Ident)
		if !ok || id.Name == "_" {
			return nil
		}
		err := u.Object(id)
		if err == nil || u.Info.Defs[id] == nil && !u.errors[err] {
			return nil
		}
		branch, ok := body[1].(*ast.IfStmt)
		if !ok || branch.Init != nil || !u.ErrorTest(branch.Cond, err) {
			return nil
		}
		failure := reply.Failure(u.Package, branch, h.Writer, h.Request)
		if failure == nil || !u.exact(parse.Args[1], 10) || !u.exact(parse.Args[2], 64) {
			return nil
		}
		path := binding.Call(parse.Args[0], 1)
		if !u.Method(path, h.Request, "PathValue") {
			return nil
		}
		name, ok := u.String(path.Args[0])
		if !ok || name == "" {
			return nil
		}
		u.parsed[u.Info.Defs[value]] = name
		u.errors[err] = true
		ep.PathChecks = append(ep.PathChecks, endpoint.PathCheck{Name: name, Failure: *failure})
		body = body[2:]
	}
	return body
}

func (u *reader) exact(x ast.Expr, want int64) bool {
	value := u.Info.Types[x].Value
	if value == nil || value.Kind() != constant.Int {
		return false
	}
	n, ok := constant.Int64Val(value)
	return ok && n == want
}
