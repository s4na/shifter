package flows

import (
	"go/ast"
	"go/constant"
	"go/types"
	"unicode/utf8"
)

// Render records arguments of a terminal local call. Its signature alone
// cannot tell how the helper uses the name, status or application data.
type Render struct {
	Declaration string `json:"declaration"`
	Name        string `json:"name"`
	Status      int    `json:"status"`
	Data        string `json:"data"`
	DataEnd     string `json:"data_end"`
}

// Accept only an entire finish hook. A preceding assignment, logging
// statement or another write still belongs to an individual hook.
func (b *builder) render(stmt ast.Stmt) *Render {
	expr, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return nil
	}
	c, ok := ast.Unparen(expr.X).(*ast.CallExpr)
	if !ok || c.Ellipsis.IsValid() || len(c.Args) != 5 || !b.Same(c.Args[0], b.h.Writer) || !b.Same(c.Args[1], b.h.Request) || b.Replaced(b.h.Body, b.h.Request) {
		return nil
	}
	fn := b.Function(c.Fun)
	if fn == nil || fn.Body == nil || fn.Type.TypeParams != nil || fn.Type.Results != nil || !b.SameReceiver(b.h, fn, c.Fun) {
		return nil
	}
	params := fn.Type.Params.List
	if len(params) != 5 {
		return nil
	}
	for _, field := range params {
		if len(field.Names) > 1 {
			return nil
		}
	}
	request, ptr := ast.Unparen(params[1].Type).(*ast.StarExpr)
	if !ptr || !b.Symbol(request.X, "net/http", "Request") || !b.Symbol(params[0].Type, "net/http", "ResponseWriter") ||
		!b.Same(params[2].Type, types.Universe.Lookup("string")) || !b.Same(params[3].Type, types.Universe.Lookup("int")) {
		return nil
	}
	data := c.Args[4]
	want, named := b.Info.TypeOf(params[4].Type).(*types.Named)
	if !named || !types.Identical(want, b.Info.TypeOf(data)) {
		return nil
	}
	if _, ok := want.Underlying().(*types.Struct); !ok {
		return nil
	}
	switch ast.Unparen(data).(type) {
	case *ast.Ident, *ast.CompositeLit:
	default:
		return nil
	}
	name, ok := b.String(c.Args[2])
	status := b.Info.Types[c.Args[3]].Value
	if !ok || name == "" || !utf8.ValidString(name) || status == nil || status.Kind() != constant.Int {
		return nil
	}
	code, ok := constant.Int64Val(status)
	if !ok || code < 200 || code > 599 {
		return nil
	}
	return &Render{Declaration: b.at(fn.Pos()), Name: name, Status: int(code), Data: b.at(data.Pos()), DataEnd: b.at(data.End())}
}
