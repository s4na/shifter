package responses

import (
	"go/ast"
	"go/constant"
	"go/types"

	"github.com/s4na/shifter/internal/gojson"
	"github.com/s4na/shifter/internal/routes/gohandler"
)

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
	if v := s.Info.Types[x].Value; v != nil && v.Kind() == constant.Int {
		if code, ok := constant.Int64Val(v); ok && code >= 200 && code <= 599 {
			return int(code)
		}
	}
	if sel, ok := ast.Unparen(x).(*ast.SelectorExpr); ok && s.Symbol(sel, "net/http", sel.Sel.Name) {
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
func (s *scanner) response(stmt ast.Stmt, h gohandler.Handler) (Response, bool) {
	c := callOf(stmt)
	if c == nil {
		return Response{}, false
	}
	args := c.Args
	if sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr); ok && s.Same(sel.X, h.Writer) && len(args) == 1 {
		switch sel.Sel.Name {
		case "WriteHeader":
			return Response{Kind: "status", Status: s.status(args[0])}, true
		case "Write":
			data, ok := ast.Unparen(args[0]).(*ast.CallExpr)
			if !ok || len(data.Args) != 1 {
				return Response{}, true
			}
			arr, ok := ast.Unparen(data.Fun).(*ast.ArrayType)
			if !ok || arr.Len != nil || !s.Same(arr.Elt, types.Universe.Lookup("byte")) {
				return Response{}, true
			}
			return s.withValue("text", 200, data.Args[0])
		}
	}
	if sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr); ok && sel.Sel.Name == "Encode" && len(args) == 1 {
		enc, ok := ast.Unparen(sel.X).(*ast.CallExpr)
		if ok && !enc.Ellipsis.IsValid() && len(enc.Args) == 1 && s.Symbol(enc.Fun, "encoding/json", "NewEncoder") && s.Same(enc.Args[0], h.Writer) {
			if obj := gojson.Inspect(&s.Info, args[0]); obj != nil {
				return Response{Kind: "json_object", Status: 200, JSONObject: obj}, true
			}
		}
	}
	if len(args) < 2 || !s.Same(args[0], h.Writer) {
		return Response{}, false
	}
	switch {
	case s.Symbol(c.Fun, "net/http", "NotFound") && len(args) == 2 && s.Same(args[1], h.Request):
		return Response{Kind: "not_found", Status: 404}, true
	case s.Symbol(c.Fun, "net/http", "Error") && len(args) == 3:
		return s.withValue("error", s.status(args[2]), args[1])
	case s.Symbol(c.Fun, "net/http", "Redirect") && len(args) == 4 && s.Same(args[1], h.Request):
		return s.withValue("redirect", s.status(args[3]), args[2])
	case len(args) == 2 && (s.Symbol(c.Fun, "io", "WriteString") || s.Symbol(c.Fun, "fmt", "Fprint") || s.Symbol(c.Fun, "fmt", "Fprintln")):
		r, _ := s.withValue("text", 200, args[1])
		if s.Symbol(c.Fun, "fmt", "Fprintln") {
			r.Value += "\n"
		}
		return r, true
	}
	return Response{}, false
}

func (s *scanner) withValue(kind string, status int, x ast.Expr) (Response, bool) {
	v, ok := s.String(x)
	if !ok {
		return Response{}, true
	}
	return Response{Kind: kind, Status: status, Value: v}, true
}
