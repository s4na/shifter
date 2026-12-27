package responses

import (
	"go/ast"
	"go/constant"
	"go/types"
)

func (s *scanner) same(x ast.Expr, obj types.Object) bool {
	id, ok := ast.Unparen(x).(*ast.Ident)
	return ok && obj != nil && s.info.Uses[id] == obj
}

func (s *scanner) symbol(x ast.Expr, path, name string) bool {
	sel, ok := ast.Unparen(x).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	id, ok := ast.Unparen(sel.X).(*ast.Ident)
	if !ok {
		return false
	}
	pkg, ok := s.info.Uses[id].(*types.PkgName)
	return ok && pkg.Imported().Path() == path
}

func (s *scanner) str(x ast.Expr) (string, bool) {
	v := s.info.Types[x]
	if v.Value == nil || v.Value.Kind() != constant.String {
		return "", false
	}
	// In particular, a named string type can override fmt.Fprint.
	if _, ok := types.Unalias(v.Type).(*types.Basic); !ok {
		return "", false
	}
	return constant.StringVal(v.Value), true
}

// Standard library imports deliberately stay unresolved during scanning.
var statuses = map[string]int{
	"StatusOK": 200, "StatusCreated": 201, "StatusAccepted": 202,
	"StatusNoContent": 204, "StatusResetContent": 205, "StatusPartialContent": 206,
	"StatusMovedPermanently": 301, "StatusFound": 302, "StatusSeeOther": 303,
	"StatusNotModified": 304, "StatusTemporaryRedirect": 307, "StatusPermanentRedirect": 308,
	"StatusBadRequest": 400, "StatusUnauthorized": 401, "StatusForbidden": 403,
	"StatusNotFound": 404, "StatusMethodNotAllowed": 405, "StatusNotAcceptable": 406,
	"StatusRequestTimeout": 408, "StatusConflict": 409, "StatusGone": 410,
	"StatusPreconditionFailed": 412, "StatusRequestEntityTooLarge": 413,
	"StatusUnsupportedMediaType": 415, "StatusUnprocessableEntity": 422,
	"StatusTooManyRequests": 429, "StatusInternalServerError": 500, "StatusNotImplemented": 501,
	"StatusBadGateway": 502, "StatusServiceUnavailable": 503, "StatusGatewayTimeout": 504,
}

func (s *scanner) status(x ast.Expr) int {
	if v := s.info.Types[x].Value; v != nil && v.Kind() == constant.Int {
		if code, ok := constant.Int64Val(v); ok && code >= 200 && code <= 599 {
			return int(code)
		}
	}
	if sel, ok := ast.Unparen(x).(*ast.SelectorExpr); ok && s.symbol(sel, "net/http", sel.Sel.Name) {
		return statuses[sel.Sel.Name]
	}
	return 0
}

func callOf(stmt ast.Stmt) *ast.CallExpr {
	if e, ok := stmt.(*ast.ExprStmt); ok {
		if c, ok := ast.Unparen(e.X).(*ast.CallExpr); ok && !c.Ellipsis.IsValid() {
			return c
		}
	}
	return nil
}

// The second result indicates a recognized response call. An invalid zero
// response records an issue for a dynamic argument, even when another
// branch in this handler has a supported response.
func (s *scanner) response(stmt ast.Stmt, h handler) (Response, bool) {
	c := callOf(stmt)
	if c == nil {
		return Response{}, false
	}
	args := c.Args
	if sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr); ok && s.same(sel.X, h.writer) && len(args) == 1 {
		switch sel.Sel.Name {
		case "WriteHeader":
			return Response{Kind: "status", Status: s.status(args[0])}, true
		case "Write":
			data, ok := ast.Unparen(args[0]).(*ast.CallExpr)
			if !ok || len(data.Args) != 1 {
				return Response{}, true
			}
			arr, ok := ast.Unparen(data.Fun).(*ast.ArrayType)
			if !ok || arr.Len != nil || !s.same(arr.Elt, types.Universe.Lookup("byte")) {
				return Response{}, true
			}
			return s.withValue("text", 200, data.Args[0])
		}
	}
	if len(args) < 2 || !s.same(args[0], h.writer) {
		return Response{}, false
	}
	switch {
	case s.symbol(c.Fun, "net/http", "NotFound") && len(args) == 2 && s.same(args[1], h.request):
		return Response{Kind: "not_found", Status: 404}, true
	case s.symbol(c.Fun, "net/http", "Error") && len(args) == 3:
		return s.withValue("error", s.status(args[2]), args[1])
	case s.symbol(c.Fun, "net/http", "Redirect") && len(args) == 4 && s.same(args[1], h.request):
		return s.withValue("redirect", s.status(args[3]), args[2])
	case len(args) == 2 && (s.symbol(c.Fun, "io", "WriteString") || s.symbol(c.Fun, "fmt", "Fprint") || s.symbol(c.Fun, "fmt", "Fprintln")):
		r, _ := s.withValue("text", 200, args[1])
		if s.symbol(c.Fun, "fmt", "Fprintln") {
			r.Value += "\n"
		}
		return r, true
	}
	return Response{}, false
}

func (s *scanner) withValue(kind string, status int, x ast.Expr) (Response, bool) {
	v, ok := s.str(x)
	if !ok {
		return Response{}, true
	}
	return Response{Kind: kind, Status: status, Value: v}, true
}
