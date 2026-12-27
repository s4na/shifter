package startup

import (
	"go/ast"
	"go/token"
	"strconv"
)

// Rack owns the listening socket. Recognize a port setting only when it is
// local to the final listener. Never expose source environment variables to
// handlers or read the converter's own environment.
func (v checker) listener(body []ast.Stmt) []ast.Stmt {
	n := len(body)
	if n < 4 {
		return body
	}
	start, ok := body[n-3].(*ast.AssignStmt)
	if !ok || start.Tok != token.DEFINE || len(start.Lhs) != 1 || len(start.Rhs) != 1 {
		return body
	}
	env := v.call(start.Rhs[0], "os", "Getenv", 1)
	id, _ := start.Lhs[0].(*ast.Ident)
	port := v.info.Defs[id]
	if env == nil || port == nil {
		return body
	}
	if key, ok := literal(env.Args[0]); !ok || key == "" {
		return body
	}
	fallback, ok := body[n-2].(*ast.IfStmt)
	if !ok || fallback.Init != nil || fallback.Else != nil || len(fallback.Body.List) != 1 {
		return body
	}
	cond, ok := ast.Unparen(fallback.Cond).(*ast.BinaryExpr)
	if !ok || cond.Op != token.EQL || v.obj(cond.X) != port {
		return body
	}
	if s, ok := literal(cond.Y); !ok || s != "" {
		return body
	}
	assign, ok := fallback.Body.List[0].(*ast.AssignStmt)
	if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || v.obj(assign.Lhs[0]) != port || len(assign.Rhs) != 1 {
		return body
	}
	value, ok := literal(assign.Rhs[0])
	if !ok {
		return body
	}
	if _, err := strconv.ParseUint(value, 10, 16); err != nil {
		return body
	}
	x := expression(body[n-1])
	if fatal := v.call(x, "log", "Fatal", 1); fatal != nil {
		x = fatal.Args[0]
	}
	launch := v.call(x, "net/http", "ListenAndServe", 2)
	if launch == nil {
		return body
	}
	addr, ok := ast.Unparen(launch.Args[0]).(*ast.BinaryExpr)
	if !ok || addr.Op != token.ADD || v.obj(addr.Y) != port {
		return body
	}
	if s, ok := literal(addr.X); !ok || s != ":" {
		return body
	}
	for site, obj := range v.info.Uses {
		if obj == port && site.Pos() > addr.End() {
			return body
		}
	}
	launch.Args[0] = &ast.BasicLit{Kind: token.STRING, ValuePos: addr.Pos(), Value: strconv.Quote(":" + value)}
	return append(body[:n-3], body[n-1])
}
