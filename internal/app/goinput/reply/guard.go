package reply

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/goinput/binding"
)

// Guard keeps the object identities of both variables so a second parse
// cannot silently reuse a previously checked input or an unrelated error.
type Guard struct {
	Value, Err types.Object
	NewError   bool
	Check      endpoint.PathCheck
}

// ParseGuard requires an immediately checked decimal ParseInt of one capture.
func ParseGuard(u *binding.Package, h binding.Handler, body []ast.Stmt) *Guard {
	if len(body) < 2 {
		return nil
	}
	a := binding.Assign(body[0], token.DEFINE, 2)
	if a == nil {
		return nil
	}
	parse := binding.Call(a.Rhs[0], 3)
	if parse == nil || !u.Symbol(parse.Fun, "strconv", "ParseInt") {
		return nil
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
	branch, ok := body[1].(*ast.IfStmt)
	if err == nil || !ok || branch.Init != nil || !u.ErrorTest(branch.Cond, err) {
		return nil
	}
	failure := Failure(u, branch, h.Writer, h.Request)
	base, _ := Integer(u, parse.Args[1])
	bits, ok := Integer(u, parse.Args[2])
	if failure == nil || base != 10 || !ok || bits < 1 || bits > 64 {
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
	return &Guard{Value: u.Info.Defs[value], Err: err, NewError: u.Info.Defs[id] != nil,
		Check: endpoint.PathCheck{Name: name, Bits: int(bits), Failure: *failure}}
}

func Integer(u *binding.Package, x ast.Expr) (int64, bool) {
	v := u.Info.Types[x].Value
	if v == nil || v.Kind() != constant.Int {
		return 0, false
	}
	return constant.Int64Val(v)
}
