package goinput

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

func (u *goUnit) literal(e ast.Expr) (any, bool) {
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
			val, ok := u.literal(kv.Value)
			if !ok {
				return nil, false
			}
			dict[key] = val
		}
		return dict, true
	case *types.Slice:
		list := make([]any, 0, len(lit.Elts))
		for _, elem := range lit.Elts {
			val, ok := u.literal(elem)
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

func (u *goUnit) status(stmt ast.Stmt, w types.Object) int {
	call := binding.Statement(stmt, 1)
	if !u.Method(call, w, "WriteHeader") {
		return 0
	}
	return u.statusCode(call.Args[0])
}

func (u *goUnit) statusCode(arg ast.Expr) int {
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

func (u *goUnit) contentType(s ast.Stmt, w types.Object) string {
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

func (u *goUnit) encoded(s ast.Stmt, w types.Object) ast.Expr {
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

func (u *goUnit) plain(s ast.Stmt, w types.Object) (string, bool) {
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

type goJSONReply struct {
	content string
	status  int
	value   ast.Expr
}

// Read either a direct Encode call or one local writer helper. Every argument
// to such a helper must be accounted for, including the HTTP status.
func (u *goUnit) jsonReply(body []ast.Stmt, w types.Object) (goJSONReply, bool) {
	out := goJSONReply{status: 200}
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
				out.status = u.statusCode(c.Args[1])
				if params == nil || out.status == 0 {
					return out, false
				}
				w, status, payload = params[0], params[1], params[2]
				if status == nil {
					return out, false
				}
			}
			out.value = c.Args[len(c.Args)-1]
			body = helper.Body.List
		}
	}
	if len(body) > 0 {
		if out.content = u.contentType(body[0], w); out.content != "" {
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
		out.status = u.status(body[0], w)
		body = body[1:]
	}
	if len(body) != 1 || out.status == 0 || out.status == 204 || out.status == 304 {
		return out, false
	}
	value := u.encoded(body[0], w)
	if out.value != nil {
		return out, u.Same(value, payload)
	}
	out.value = value
	return out, value != nil
}

func (u *goUnit) staticReply(ep *endpoint.Spec, body []ast.Stmt, w types.Object) bool {
	if reply, ok := u.jsonReply(body, w); ok {
		value, ok := u.literal(reply.value)
		if !ok {
			return false
		}
		if reply.content == "" {
			encoded, err := json.Marshal(value)
			if err != nil {
				return false
			}
			reply.content = http.DetectContentType(append(encoded, '\n'))
		}
		ep.Kind, ep.Status, ep.Body, ep.ContentType = "json", reply.status, value, reply.content
		return true
	}
	var content string
	if len(body) > 0 {
		if content = u.contentType(body[0], w); content != "" {
			body = body[1:]
		}
	}
	status := 200
	if len(body) > 0 {
		if code := u.status(body[0], w); code != 0 {
			status = code
			body = body[1:]
		}
	}
	if len(body) == 0 {
		ep.Kind, ep.Status, ep.ContentType = "empty", status, content
		return true
	}
	if len(body) != 1 || status == 204 || status == 304 {
		return false
	}
	if text, ok := u.plain(body[0], w); ok {
		if content == "" {
			content = http.DetectContentType([]byte(text))
		}
		ep.Kind, ep.Status, ep.Body, ep.ContentType = "text", status, text, content
		return true
	}
	return false
}
