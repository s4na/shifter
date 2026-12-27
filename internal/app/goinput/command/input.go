package command

import (
	"go/ast"
	"go/token"
	"go/types"
	"reflect"
	"strconv"
	"strings"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/goinput/binding"
	"github.com/s4na/shifter/internal/app/goinput/reply"
)

// Track the declared variable and the exact field object selected by
// each SQL argument. A matching field name on another value is unrelated.
type sourceInput struct {
	variable types.Object
	keys     map[types.Object]string
	spec     *endpoint.JSONInput
}

func (in sourceInput) argument(u *binding.Package, r types.Object, arg ast.Expr) (endpoint.Binding, bool) {
	if path := binding.Call(arg, 1); u.Method(path, r, "PathValue") {
		key, ok := u.String(path.Args[0])
		return endpoint.Binding{Path: key}, ok
	}
	sel, ok := ast.Unparen(arg).(*ast.SelectorExpr)
	if !ok || !u.Same(sel.X, in.variable) {
		return endpoint.Binding{}, false
	}
	key, ok := in.keys[u.Info.Uses[sel.Sel]]
	return endpoint.Binding{Field: key}, ok
}

func inputPrefix(u *binding.Package, h binding.Handler) (sourceInput, []ast.Stmt) {
	body := h.Body.List
	decl, ok := body[0].(*ast.DeclStmt)
	if !ok {
		return sourceInput{}, body
	}
	group, ok := decl.Decl.(*ast.GenDecl)
	if !ok || group.Tok != token.VAR || len(group.Specs) != 1 {
		return sourceInput{}, nil
	}
	spec := group.Specs[0].(*ast.ValueSpec)
	if len(spec.Names) != 1 || len(spec.Values) != 0 {
		return sourceInput{}, nil
	}
	variable := u.Object(spec.Names[0])
	if variable == nil {
		return sourceInput{}, nil
	}
	in := sourceInput{variable: variable, keys: map[types.Object]string{}, spec: &endpoint.JSONInput{}}
	if !in.loadFields() {
		return sourceInput{}, nil
	}
	rest := in.decoder(u, body[1:], h)
	return in, rest
}

func (in sourceInput) loadFields() bool {
	raw := types.Unalias(in.variable.Type())
	if named, ok := raw.(*types.Named); ok {
		for method := range named.Methods() {
			if method.Name() == "UnmarshalJSON" || method.Name() == "UnmarshalText" {
				return false
			}
		}
	}
	st, ok := raw.Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for i := 0; i < st.NumFields(); i++ {
		field := st.Field(i)
		if !field.Exported() || field.Embedded() {
			return false
		}
		name := field.Name()
		if tag := st.Tag(i); tag != "" {
			value, ok := reflect.StructTag(tag).Lookup("json")
			if !ok || tag != "json:"+strconv.Quote(value) {
				return false
			}
			key, options, _ := strings.Cut(value, ",")
			if options != "" && options != "omitempty" {
				return false
			}
			if key != "" {
				name = key
			}
		}
		f := endpoint.Field{Name: name}
		typ := types.Unalias(field.Type())
		if ptr, ok := typ.(*types.Pointer); ok {
			f.Nullable = true
			typ = types.Unalias(ptr.Elem())
		}
		switch typ {
		case types.Typ[types.Int], types.Typ[types.Int64]:
			f.Kind = "integer"
		case types.Typ[types.String]:
			f.Kind = "string"
		case types.Typ[types.Bool]:
			f.Kind = "boolean"
		default:
			return false
		}
		in.keys[field] = name
		in.spec.Fields = append(in.spec.Fields, f)
	}
	return true
}

func newDecoder(u *binding.Package, expr ast.Expr, r types.Object) bool {
	call := binding.Call(expr, 1)
	if call == nil || !u.Symbol(call.Fun, "encoding/json", "NewDecoder") {
		return false
	}
	sel, ok := ast.Unparen(call.Args[0]).(*ast.SelectorExpr)
	return ok && u.Same(sel.X, r) && sel.Sel.Name == "Body"
}

// Accept only a decoder constructed from this request, with its error
// handled before executing the statement.
func (in sourceInput) decoder(u *binding.Package, body []ast.Stmt, h binding.Handler) []ast.Stmt {
	if len(body) < 2 {
		return nil
	}
	var decoder types.Object
	if a := binding.Assign(body[0], token.DEFINE, 1); a != nil && newDecoder(u, a.Rhs[0], h.Request) {
		decoder = u.Object(a.Lhs[0])
		body = body[1:]
		if u.Method(binding.Statement(body[0], 0), decoder, "DisallowUnknownFields") {
			in.spec.Strict = true
			body = body[1:]
		}
	}
	if len(body) < 2 {
		return nil
	}
	branch, ok := body[0].(*ast.IfStmt)
	if !ok {
		return nil
	}
	a := binding.Assign(branch.Init, token.DEFINE, 1)
	if a == nil || !u.ErrorTest(branch.Cond, u.Object(a.Lhs[0])) {
		return nil
	}
	decode := binding.Call(a.Rhs[0], 1)
	if decode == nil {
		return nil
	}
	sel, ok := ast.Unparen(decode.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Decode" {
		return nil
	}
	if decoder != nil && !u.Same(sel.X, decoder) || decoder == nil && !newDecoder(u, sel.X, h.Request) {
		return nil
	}
	ptr, ok := ast.Unparen(decode.Args[0]).(*ast.UnaryExpr)
	if !ok || ptr.Op != token.AND || !u.Same(ptr.X, in.variable) {
		return nil
	}
	failure := reply.Failure(u, branch, h.Writer, h.Request)
	if failure == nil {
		return nil
	}
	in.spec.Failure = *failure
	return body[1:]
}
