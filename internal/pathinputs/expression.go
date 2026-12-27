package pathinputs

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strings"
	"unicode/utf8"
)

// Only the exact signed decimal, 64-bit conversion is supported. An
// unsupported wrapper around a PathValue remains the caller's work.
func (s scanner) expression(c *ast.CallExpr) (Input, bool) {
	x := c
	integer := s.parseInt(c)
	if integer {
		input, ok := ast.Unparen(c.Args[0]).(*ast.CallExpr)
		if !ok {
			return Input{}, false
		}
		x = input
	}
	if key, ok := s.path(x, s.request); ok {
		name, valid := s.name(key)
		if !valid {
			return Input{}, true
		}
		return Input{Integer: integer, Sources: []Source{{"path", name}}}, true
	}
	if integer || len(c.Args) == 0 || c.Ellipsis.IsValid() || !s.Same(c.Args[0], s.request) {
		return Input{}, false
	}
	fn := s.Function(c.Fun)
	if fn == nil || fn.Body == nil || fn.Recv != nil || fn.Type.TypeParams != nil || fn.Type.Results == nil {
		return Input{}, false
	}
	results := fn.Type.Results.List
	if len(results) != 1 || len(results[0].Names) != 0 || !s.Same(results[0].Type, types.Universe.Lookup("int64")) {
		return Input{}, false
	}
	params := fn.Type.Params.List
	if len(params) != len(c.Args) || len(params[0].Names) != 1 {
		return Input{}, false
	}
	req, ok := ast.Unparen(params[0].Type).(*ast.StarExpr)
	if !ok || !s.Symbol(req.X, "net/http", "Request") {
		return Input{}, false
	}
	request := s.Info.Defs[params[0].Names[0]]
	var sources []Source
	switch len(params) {
	case 2:
		if len(params[1].Names) != 1 || !s.Same(params[1].Type, types.Universe.Lookup("string")) {
			return Input{}, false
		}
		key := s.Info.Defs[params[1].Names[0]]
		arg, ok := s.returnedNumber(fn.Body.List)
		if !ok {
			return Input{}, false
		}
		path, ok := s.path(arg, request)
		if !ok || !s.Same(path, key) {
			return Input{}, false
		}
		name, ok := s.name(c.Args[1])
		if !ok {
			return Input{}, true
		}
		sources = []Source{{"path", name}}
	case 1:
		sources = s.fallback(fn.Body.List, request)
		if len(sources) == 0 {
			return Input{}, false
		}
	default:
		return Input{}, false
	}
	return Input{Helper: s.at(fn.Pos()), Integer: true, Sources: sources}, true
}

func (s scanner) name(x ast.Expr) (string, bool) {
	name, ok := s.String(x)
	return name, ok && name != "" && utf8.ValidString(name) && !strings.ContainsRune(name, 0)
}

func (s scanner) path(x ast.Expr, request types.Object) (ast.Expr, bool) {
	c, ok := ast.Unparen(x).(*ast.CallExpr)
	if !ok || len(c.Args) != 1 || c.Ellipsis.IsValid() {
		return nil, false
	}
	sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	return c.Args[0], ok && sel.Sel.Name == "PathValue" && s.Same(sel.X, request)
}

func (s scanner) parseInt(c *ast.CallExpr) bool {
	if !s.Symbol(c.Fun, "strconv", "ParseInt") || len(c.Args) != 3 || c.Ellipsis.IsValid() {
		return false
	}
	exact := func(x ast.Expr, n int64) bool {
		v := s.Info.Types[x].Value
		if v == nil || v.Kind() != constant.Int {
			return false
		}
		value, ok := constant.Int64Val(v)
		return ok && value == n
	}
	return exact(c.Args[1], 10) && exact(c.Args[2], 64)
}

// Require n, _ := strconv.ParseInt(expression, 10, 64) followed by return n.
func (s scanner) returnedNumber(list []ast.Stmt) (ast.Expr, bool) {
	if len(list) != 2 {
		return nil, false
	}
	a, ok := list[0].(*ast.AssignStmt)
	if !ok || a.Tok != token.DEFINE || len(a.Lhs) != 2 || len(a.Rhs) != 1 {
		return nil, false
	}
	name, ok := a.Lhs[0].(*ast.Ident)
	blank, discard := a.Lhs[1].(*ast.Ident)
	if !ok || !discard || blank.Name != "_" {
		return nil, false
	}
	ret, ok := list[1].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 || !s.Same(ret.Results[0], s.Info.Defs[name]) {
		return nil, false
	}
	c, ok := ast.Unparen(a.Rhs[0]).(*ast.CallExpr)
	if !ok || !s.parseInt(c) {
		return nil, false
	}
	return c.Args[0], true
}
