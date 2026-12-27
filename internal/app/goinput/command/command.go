// Package command accepts complete Go handlers with a single SQLite write.
package command

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/goinput/binding"
	"github.com/s4na/shifter/internal/app/goinput/reply"
)

// Analyze accepts the entire sequence or leave the route unbound. A recognized SQL
// call alone cannot establish that authorization, error handling or side
// effects have been preserved.
func Analyze(u *binding.Package, h binding.Handler) *endpoint.Spec {
	body, w, r := h.Body.List, h.Writer, h.Request
	if len(body) < 2 {
		return nil
	}
	assign, branch, rest := execGuard(body)
	if assign == nil || branch == nil || !u.ErrorTest(branch.Cond, u.Object(assign.Lhs[1])) {
		return nil
	}
	args := u.DBArgs(binding.Call(assign.Rhs[0], -1), r, "Exec")
	if len(args) < 2 {
		return nil
	}
	command := &endpoint.Exec{}
	sql, ok := u.String(args[0])
	if !ok {
		return nil
	}
	command.SQL = sql
	for _, arg := range args[1:] {
		path := binding.Call(arg, 1)
		if !u.Method(path, r, "PathValue") {
			return nil
		}
		name, ok := u.String(path.Args[0])
		if !ok {
			return nil
		}
		command.Bindings = append(command.Bindings, endpoint.Binding{Path: name})
	}
	failure := failureReply(u, branch, w, r)
	if failure == nil {
		return nil
	}
	command.Failure = *failure
	if !blank(assign.Lhs[0]) {
		// A variable declared by an if initializer cannot be used after it.
		if branch.Init != nil {
			return nil
		}
		command.Zero, rest = zeroRows(u, rest, u.Object(assign.Lhs[0]), w, r, *failure)
		if command.Zero == nil {
			return nil
		}
	}
	if len(rest) != 1 {
		return nil
	}
	candidate := endpoint.Spec{Route: h.Route, Kind: "exec", Status: reply.Status(u, rest[0], w), Exec: command}
	if candidate.Validate() != nil {
		return nil
	}
	return &candidate
}

func blank(expr ast.Expr) bool {
	id, ok := ast.Unparen(expr).(*ast.Ident)
	return ok && id.Name == "_"
}

func execGuard(body []ast.Stmt) (*ast.AssignStmt, *ast.IfStmt, []ast.Stmt) {
	if branch, ok := body[0].(*ast.IfStmt); ok {
		return binding.Assign(branch.Init, token.DEFINE, 2), branch, body[1:]
	}
	branch, ok := body[1].(*ast.IfStmt)
	if !ok || branch.Init != nil {
		return nil, nil, nil
	}
	return binding.Assign(body[0], token.DEFINE, 2), branch, body[2:]
}

func failureReply(u *binding.Package, branch *ast.IfStmt, w, r types.Object) *endpoint.ErrorReply {
	if branch.Else != nil || len(branch.Body.List) != 2 {
		return nil
	}
	ret, ok := branch.Body.List[1].(*ast.ReturnStmt)
	if !ok || len(ret.Results) > 0 {
		return nil
	}
	stmt := branch.Body.List[0]
	if code := reply.Status(u, stmt, w); code != 0 {
		return &endpoint.ErrorReply{Status: code}
	}
	call := binding.Statement(stmt, -1)
	if call == nil || len(call.Args) < 2 || !u.Same(call.Args[0], w) {
		return nil
	}
	if len(call.Args) == 2 && u.Symbol(call.Fun, "net/http", "NotFound") && u.Same(call.Args[1], r) {
		message := "404 page not found"
		return &endpoint.ErrorReply{Status: 404, Message: &message}
	}
	if len(call.Args) != 3 || !u.Symbol(call.Fun, "net/http", "Error") {
		return nil
	}
	message, ok := u.String(call.Args[1])
	if !ok {
		return nil
	}
	return &endpoint.ErrorReply{Status: reply.StatusCode(u, call.Args[2]), Message: &message}
}

// SQLite exposes the number of changed rows on the same connection. This
// flag determines whether zero rows should be treated as an HTTP failure.
func zeroRows(u *binding.Package, body []ast.Stmt, result, w, r types.Object, failure endpoint.ErrorReply) (*endpoint.ErrorReply, []ast.Stmt) {
	if len(body) < 2 {
		return nil, nil
	}
	a, branch, rest := execGuard(body)
	if a == nil || branch == nil || !u.Method(binding.Call(a.Rhs[0], 0), result, "RowsAffected") {
		return nil, nil
	}
	if !blank(a.Lhs[1]) {
		if branch.Init != nil || !u.ErrorTest(branch.Cond, u.Object(a.Lhs[1])) || len(rest) < 2 {
			return nil, nil
		}
		reply := failureReply(u, branch, w, r)
		if reply == nil || !sameError(*reply, failure) {
			return nil, nil
		}
		branch, _ = rest[0].(*ast.IfStmt)
		if branch == nil || branch.Init != nil {
			return nil, nil
		}
		rest = rest[1:]
	}
	cond, ok := ast.Unparen(branch.Cond).(*ast.BinaryExpr)
	if !ok || cond.Op != token.EQL || !u.Same(cond.X, u.Object(a.Lhs[0])) {
		return nil, nil
	}
	value := u.Info.Types[cond.Y].Value
	if value == nil || value.Kind() != constant.Int || constant.Sign(value) != 0 {
		return nil, nil
	}
	return failureReply(u, branch, w, r), rest
}

func sameError(a, b endpoint.ErrorReply) bool {
	return a.Status == b.Status && (a.Message == b.Message || a.Message != nil && b.Message != nil && *a.Message == *b.Message)
}
