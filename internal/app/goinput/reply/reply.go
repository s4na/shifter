// Package reply recognizes complete HTTP response statements and JSON writers.
package reply

import (
	"encoding/json"
	"go/ast"
	"go/constant"
	"go/types"
	"math"
	"mime"
	"net/http"
	"strings"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/goinput/binding"
	"github.com/s4na/shifter/internal/gojson"
)

// Restrict response values to ordinary JSON data. User-defined types can
// implement MarshalJSON/MarshalText, []byte is encoded as base64, and arrays
// may have implicit zero values.
func goLiteralType(typ types.Type) bool {
	switch v := typ.(type) {
	case *types.Alias:
		return goLiteralType(types.Unalias(v))
	case *types.Basic:
		return v.Info()&(types.IsString|types.IsInteger|types.IsBoolean|types.IsFloat) != 0
	case *types.Map:
		return v.Key() == types.Typ[types.String] && goLiteralType(v.Elem())
	case *types.Slice:
		return !types.Identical(v.Elem(), types.Typ[types.Uint8]) && goLiteralType(v.Elem())
	case *types.Interface:
		return v.Empty()
	default:
		return false
	}
}

func Literal(u *binding.Package, e ast.Expr) (any, bool) {
	if u.Same(e, types.Universe.Lookup("nil")) {
		return nil, true
	}
	if !goLiteralType(u.Info.TypeOf(e)) {
		return nil, false
	}
	if v := u.Info.Types[e].Value; v != nil {
		switch v.Kind() {
		case constant.String:
			return u.String(e)
		case constant.Bool:
			return constant.BoolVal(v), true
		case constant.Int:
			return constant.Int64Val(v)
		case constant.Float:
			// An untyped floating-point constant passed to Encode defaults
			// to float64. The conversion may round decimal literals.
			if types.Identical(u.Info.TypeOf(e), types.Typ[types.Float32]) {
				x, _ := constant.Float32Val(v)
				return x, !math.IsInf(float64(x), 0)
			}
			x, _ := constant.Float64Val(v)
			return x, !math.IsInf(x, 0)
		}
	}
	lit, ok := ast.Unparen(e).(*ast.CompositeLit)
	if !ok {
		return nil, false
	}
	switch u.Info.TypeOf(lit).(type) {
	case *types.Map:
		dict := map[string]any{}
		for _, elem := range lit.Elts {
			kv, ok := elem.(*ast.KeyValueExpr)
			if !ok {
				return nil, false
			}
			key, ok := u.String(kv.Key)
			if _, dup := dict[key]; !ok || dup {
				return nil, false
			}
			val, ok := Literal(u, kv.Value)
			if !ok {
				return nil, false
			}
			dict[key] = val
		}
		return dict, true
	case *types.Slice:
		list := make([]any, 0, len(lit.Elts))
		for _, elem := range lit.Elts {
			val, ok := Literal(u, elem)
			if !ok {
				return nil, false
			}
			list = append(list, val)
		}
		return list, true
	}
	return nil, false
}

var goStatuses = map[string]int{
	"StatusOK": 200, "StatusCreated": 201, "StatusAccepted": 202, "StatusNoContent": 204,
	"StatusResetContent": 205, "StatusPartialContent": 206, "StatusNotModified": 304,
	"StatusBadRequest": 400, "StatusUnauthorized": 401, "StatusForbidden": 403, "StatusNotFound": 404,
	"StatusMethodNotAllowed": 405, "StatusNotAcceptable": 406, "StatusRequestTimeout": 408,
	"StatusConflict": 409, "StatusGone": 410, "StatusPreconditionFailed": 412, "StatusRequestEntityTooLarge": 413,
	"StatusUnsupportedMediaType": 415, "StatusUnprocessableEntity": 422, "StatusTooManyRequests": 429,
	"StatusInternalServerError": 500, "StatusNotImplemented": 501, "StatusBadGateway": 502,
	"StatusServiceUnavailable": 503, "StatusGatewayTimeout": 504,
}

func Status(u *binding.Package, stmt ast.Stmt, w types.Object) int {
	call := binding.Statement(stmt, 1)
	if !u.Method(call, w, "WriteHeader") {
		return 0
	}
	return StatusCode(u, call.Args[0])
}

func StatusCode(u *binding.Package, arg ast.Expr) int {
	if v := u.Info.Types[arg].Value; v != nil && v.Kind() == constant.Int {
		if code, ok := constant.Int64Val(v); ok && code >= 200 && code <= 599 {
			return int(code)
		}
	}
	if sel, ok := ast.Unparen(arg).(*ast.SelectorExpr); ok && u.Imported(sel.X, "net/http") {
		return goStatuses[sel.Sel.Name]
	}
	return 0
}

func ContentType(u *binding.Package, s ast.Stmt, w types.Object) string {
	c := binding.Statement(s, 2)
	if c == nil {
		return ""
	}
	sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Set" || !u.Method(binding.Call(sel.X, 0), w, "Header") {
		return ""
	}
	key, ok := u.String(c.Args[0])
	if !ok || !strings.EqualFold(key, "Content-Type") {
		return ""
	}
	value, ok := u.String(c.Args[1])
	if !ok || strings.ContainsAny(value, "\r\n\x00") {
		return ""
	}
	if _, _, err := mime.ParseMediaType(value); err != nil {
		return ""
	}
	return value
}

func Encoded(u *binding.Package, s ast.Stmt, w types.Object) ast.Expr {
	c := binding.Statement(s, 1)
	if c == nil {
		return nil
	}
	sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Encode" {
		return nil
	}
	encoder := binding.Call(sel.X, 1)
	if encoder == nil || !u.Symbol(encoder.Fun, "encoding/json", "NewEncoder") || !u.Same(encoder.Args[0], w) {
		return nil
	}
	return c.Args[0]
}

func plain(u *binding.Package, s ast.Stmt, w types.Object) (string, bool) {
	if c := binding.Statement(s, 1); u.Method(c, w, "Write") {
		data := binding.Call(c.Args[0], 1)
		if data == nil {
			return "", false
		}
		arr, ok := ast.Unparen(data.Fun).(*ast.ArrayType)
		if !ok || arr.Len != nil || !u.Same(arr.Elt, types.Universe.Lookup("byte")) {
			return "", false
		}
		return u.String(data.Args[0])
	}
	if c := binding.Statement(s, 2); c != nil && u.Same(c.Args[0], w) {
		value, ok := u.String(c.Args[1])
		if !ok || !goLiteralType(u.Info.TypeOf(c.Args[1])) {
			return "", false // A named type may implement fmt.Stringer.
		}
		switch {
		case u.Symbol(c.Fun, "io", "WriteString"), u.Symbol(c.Fun, "fmt", "Fprint"):
			return value, true
		case u.Symbol(c.Fun, "fmt", "Fprintln"):
			return value + "\n", true
		}
	}
	return "", false
}

type JSONResponse struct {
	Content string
	Status  int
	Value   ast.Expr
}

// Read either a direct Encode call or one local writer helper. Every argument
// to such a helper must be accounted for, including the HTTP status.
func JSON(u *binding.Package, body []ast.Stmt, w types.Object) (JSONResponse, bool) {
	out := JSONResponse{Status: 200}
	var payload, status types.Object
	if len(body) == 1 {
		if c := binding.Statement(body[0], -1); c != nil && (len(c.Args) == 2 || len(c.Args) == 3) {
			helper := u.Function(u.Object(c.Fun))
			if helper == nil || helper.Body == nil || !u.Same(c.Args[0], w) {
				return out, false
			}
			if len(c.Args) == 2 {
				params := u.Params(helper.Type, "writer", "any")
				if params == nil {
					return out, false
				}
				w, payload = params[0], params[1]
			} else {
				params := u.Params(helper.Type, "writer", "int", "any")
				out.Status = StatusCode(u, c.Args[1])
				if params == nil || out.Status == 0 {
					return out, false
				}
				w, status, payload = params[0], params[1], params[2]
				if status == nil {
					return out, false
				}
			}
			out.Value = c.Args[len(c.Args)-1]
			body = helper.Body.List
		}
	}
	if len(body) > 0 {
		if out.Content = ContentType(u, body[0], w); out.Content != "" {
			body = body[1:]
		}
	}
	if status != nil {
		if len(body) != 2 {
			return out, false
		}
		write := binding.Statement(body[0], 1)
		if !u.Method(write, w, "WriteHeader") || !u.Same(write.Args[0], status) {
			return out, false
		}
		body = body[1:]
	} else if len(body) == 2 {
		out.Status = Status(u, body[0], w)
		body = body[1:]
	}
	if len(body) != 1 || out.Status == 0 || out.Status == 204 || out.Status == 304 {
		return out, false
	}
	value := Encoded(u, body[0], w)
	if out.Value != nil {
		return out, u.Same(value, payload)
	}
	out.Value = value
	return out, value != nil
}

// Standalone recognizes a complete response without a database call.
func Standalone(u *binding.Package, h binding.Handler) *endpoint.Spec {
	ep := &endpoint.Spec{Route: h.Route}
	body, w := h.Body.List, h.Writer
	if reply, ok := JSON(u, body, w); ok {
		if object := gojson.Inspect(&u.Info, reply.Value); object != nil {
			if reply.Status == 205 {
				return nil
			}
			ep.Kind, ep.Status, ep.JSONObject = endpoint.GoJSONObject, reply.Status, object
			ep.ContentType = reply.MediaType("text/plain; charset=utf-8")
			return ep
		}
		value, ok := Literal(u, reply.Value)
		if !ok {
			return nil
		}
		if reply.Content == "" {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil
			}
			reply.Content = http.DetectContentType(append(encoded, '\n'))
		}
		ep.Kind, ep.Status, ep.Body, ep.ContentType = "json", reply.Status, value, reply.Content
		return ep
	}
	var content string
	if len(body) > 0 {
		if content = ContentType(u, body[0], w); content != "" {
			body = body[1:]
		}
	}
	status := 200
	if len(body) > 0 {
		if code := Status(u, body[0], w); code != 0 {
			status = code
			body = body[1:]
		}
	}
	if len(body) == 0 {
		// Rack forbids an explicit Content-Type on these responses.
		if content != "" && (status == 204 || status == 304) {
			return nil
		}
		ep.Kind, ep.Status, ep.ContentType = "empty", status, content
		return ep
	}
	if len(body) != 1 || status == 204 || status == 304 {
		return nil
	}
	if text, ok := plain(u, body[0], w); ok {
		// net/http sniffs a type only if the wire body contains bytes.
		if text == "" {
			ep.Kind, ep.Status, ep.ContentType = "empty", status, content
			return ep
		}
		if content == "" {
			content = http.DetectContentType([]byte(text))
		}
		ep.Kind, ep.Status, ep.Body, ep.ContentType = "text", status, text, content
		return ep
	}
	return nil
}

func (reply JSONResponse) MediaType(base string) string {
	if reply.Content != "" {
		return reply.Content
	}
	return base
}

// Failure recognizes a final status or plain-text error and a bare return.
func Failure(u *binding.Package, branch *ast.IfStmt, w, r types.Object) *endpoint.ErrorReply {
	if branch.Else != nil || len(branch.Body.List) != 2 {
		return nil
	}
	ret, ok := branch.Body.List[1].(*ast.ReturnStmt)
	if !ok || len(ret.Results) > 0 {
		return nil
	}
	stmt := branch.Body.List[0]
	if code := Status(u, stmt, w); code != 0 {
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
	return &endpoint.ErrorReply{Status: StatusCode(u, call.Args[2]), Message: &message}
}
