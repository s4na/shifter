// Package read recognizes query, scan and response chains on a resolved handler.
package read

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"reflect"
	"slices"
	"strings"
	"unicode"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/goinput/binding"
	"github.com/s4na/shifter/internal/app/goinput/reply"
	"github.com/s4na/shifter/internal/queries"
)

type reader struct {
	*binding.Package
	queries []queries.Query
	parsed  map[types.Object]string
	errors  map[types.Object]bool
}

// Analyze checks every statement, including the failure paths.
func Analyze(pkg *binding.Package, h binding.Handler, selects []queries.Query) *endpoint.Spec {
	u := reader{Package: pkg, queries: selects}
	ep := &endpoint.Spec{Route: h.Route, Status: 200}
	body := u.checks(ep, h)
	if !u.readReply(ep, body, h.Writer, h.Request) || len(ep.PathChecks) > 0 && ep.Validate() != nil {
		return nil
	}
	return ep
}

// Follow the complete query, scan and response chain. Recognizing a SELECT
// somewhere inside a handler is insufficient evidence of its HTTP behavior.
func (u *reader) readReply(ep *endpoint.Spec, body []ast.Stmt, w, r types.Object) bool {
	if len(body) < 2 {
		return false
	}
	if a := binding.Assign(body[0], token.DEFINE, 2); a != nil {
		rows, err := u.Object(a.Lhs[0]), u.Object(a.Lhs[1])
		if !u.query(ep, binding.Call(a.Rhs[0], -1), r, false) {
			return false
		}
		ep.Kind = "list"
		if len(body) == 2 {
			c := binding.Statement(body[1], 3)
			if c == nil || !u.Same(c.Args[0], w) || !u.Same(c.Args[1], rows) || !u.Same(c.Args[2], err) {
				return false
			}
			f := u.Function(u.Object(c.Fun))
			if f == nil || f.Body == nil {
				return false
			}
			args := u.Params(f.Type, "writer", "rows", "error")
			return args != nil && u.rowsReply(ep, f.Body.List, args[0], args[1], args[2])
		}
		return u.rowsReply(ep, body[1:], w, rows, err)
	}

	if len(body) < 3 {
		return false
	}
	item := u.record(body[0])
	a := binding.Assign(body[1], token.DEFINE, 1)
	if a == nil {
		a = binding.Assign(body[1], token.ASSIGN, 1)
		if a == nil || !u.errors[u.Object(a.Lhs[0])] {
			return false
		}
	}
	if item == nil {
		return false
	}
	scan := binding.Call(a.Rhs[0], -1)
	if scan == nil || !u.fields(ep, item, scan.Args) {
		return false
	}
	method, ok := ast.Unparen(scan.Fun).(*ast.SelectorExpr)
	if !ok || method.Sel.Name != "Scan" || !u.query(ep, binding.Call(method.X, -1), r, true) {
		return false
	}
	ep.Kind = "one"
	err := u.Object(a.Lhs[0])
	if len(body) == 3 {
		reply := binding.Statement(body[2], 3)
		return reply != nil && u.Same(reply.Args[0], w) && u.Same(reply.Args[1], item) && u.Same(reply.Args[2], err) && u.jsonWriter(ep, u.Object(reply.Fun))
	}
	return u.inlineRow(ep, body[2:], w, item, err)
}

func (u *reader) query(ep *endpoint.Spec, c *ast.CallExpr, r types.Object, one bool) bool {
	method := "Query"
	if one {
		method = "QueryRow"
	}
	args := u.DBArgs(c, r, method)
	if len(args) == 0 {
		return false
	}
	sql, ok := u.String(args[0])
	if !ok {
		return false
	}

	// Reuse the SQL grammar and placeholder checks from queries.Go. Match the
	// source location and SQL text, not just a function or query name.
	pos := u.Pos.PositionFor(c.Pos(), false)
	for _, q := range u.queries {
		if q.File == pos.Filename && q.Line == pos.Line && q.Single == one && sql == q.SQL && len(q.Args) == len(args)-1 {
			ep.SQL = sql
			break
		}
	}
	if ep.SQL == "" {
		return false
	}
	parts := strings.Split(ep.Route.Path, "/")
	for _, arg := range args[1:] {
		if name := u.parsed[u.Object(arg)]; name != "" {
			ep.Args = append(ep.Args, endpoint.Param{Name: name, Kind: endpoint.GoInt64})
			continue
		}
		key := binding.Call(arg, 1)
		if !u.Method(key, r, "PathValue") {
			return false
		}
		name, ok := u.String(key.Args[0])
		if !ok || (!slices.Contains(parts, ":"+name) && !slices.Contains(parts, "*"+name)) {
			return false
		}
		ep.Args = append(ep.Args, endpoint.Param{Name: name, Kind: "string"})
	}
	return true
}

func (u *reader) record(stmt ast.Stmt) types.Object {
	if a := binding.Assign(stmt, token.DEFINE, 1); a != nil && emptyComposite(a.Rhs[0]) {
		return u.Object(a.Lhs[0])
	}
	decl, ok := stmt.(*ast.DeclStmt)
	if !ok {
		return nil
	}
	d, ok := decl.Decl.(*ast.GenDecl)
	if !ok || d.Tok != token.VAR || len(d.Specs) != 1 {
		return nil
	}
	v, ok := d.Specs[0].(*ast.ValueSpec)
	if !ok || len(v.Names) != 1 || len(v.Values) != 0 {
		return nil
	}
	return u.Info.Defs[v.Names[0]]
}

// Preserve Scan order, including when it differs from declaration order.
// A custom marshaler or a partially populated struct needs a separate adapter.
func (u *reader) fields(ep *endpoint.Spec, item types.Object, args []ast.Expr) bool {
	rec, ok := item.Type().Underlying().(*types.Struct)
	if !ok || len(args) == 0 || rec.NumFields() != len(args) {
		return false
	}
	if named, ok := types.Unalias(item.Type()).(*types.Named); ok {
		for i := 0; i < named.NumMethods(); i++ {
			switch named.Method(i).Name() {
			case "MarshalJSON", "MarshalText":
				return false
			}
		}
	}
	fields := map[types.Object]endpoint.Field{}
	seen := map[string]bool{}
	for i := 0; i < rec.NumFields(); i++ {
		f := rec.Field(i)
		if !f.Exported() || f.Embedded() {
			return false
		}
		name := f.Name()
		if tag, ok := reflect.StructTag(rec.Tag(i)).Lookup("json"); ok && tag != "" {
			if tag == "-" || !goJSONKey(tag) {
				return false
			}
			name = tag
		}
		if seen[name] {
			return false
		}
		seen[name] = true
		field := endpoint.Field{Name: name}
		typ := types.Unalias(f.Type())
		if ptr, ok := typ.(*types.Pointer); ok {
			field.Nullable = true
			typ = types.Unalias(ptr.Elem())
		}
		switch typ {
		case types.Typ[types.String]:
			field.Kind = "string"
		case types.Typ[types.Int], types.Typ[types.Int64]:
			field.Kind = "integer"
		case types.Typ[types.Bool]:
			field.Kind = "boolean"
		case types.Typ[types.Float64]:
			field.Kind = "float"
		default:
			return false
		}
		fields[f] = field
	}
	for _, arg := range args {
		address, ok := ast.Unparen(arg).(*ast.UnaryExpr)
		if !ok || address.Op != token.AND {
			return false
		}
		field, ok := ast.Unparen(address.X).(*ast.SelectorExpr)
		if !ok || !u.Same(field.X, item) {
			return false
		}
		obj := u.Info.Uses[field.Sel]
		dest, ok := fields[obj]
		if !ok {
			return false
		}
		delete(fields, obj)
		ep.Fields = append(ep.Fields, dest)
	}
	return true
}

func goJSONKey(name string) bool {
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-_. ", r) {
			return false
		}
	}
	return true
}

func emptyComposite(e ast.Expr) bool {
	lit, ok := ast.Unparen(e).(*ast.CompositeLit)
	return ok && len(lit.Elts) == 0
}

func (u *reader) emptySlice(e ast.Expr) bool {
	if emptyComposite(e) {
		return true
	}
	c := binding.Call(e, 2)
	if c == nil || !u.Same(c.Fun, types.Universe.Lookup("make")) {
		return false
	}
	size := u.Info.Types[c.Args[1]].Value
	return size != nil && size.Kind() == constant.Int && constant.Sign(size) == 0
}

// Both the query and every Scan must handle errors. Rows.Err must either be
// passed to the same writer or checked separately before emitting the list.
func (u *reader) rowsReply(ep *endpoint.Spec, body []ast.Stmt, w, rows, err types.Object) bool {
	base, body := u.replyHeader(body, w)
	if len(body) < 5 {
		return false
	}
	var result ast.Expr
	var checkError func(*ast.IfStmt, types.Object) bool
	if len(body) == 5 {
		reply := binding.Statement(body[4], 3)
		if reply == nil || !u.Same(reply.Args[0], w) || !u.Method(binding.Call(reply.Args[2], 0), rows, "Err") {
			return false
		}
		writer := u.Object(reply.Fun)
		if !u.jsonWriter(ep, writer) {
			return false
		}
		result = reply.Args[1]
		checkError = func(branch *ast.IfStmt, err types.Object) bool {
			return u.errorReturn(branch, err, writer, w)
		}
	} else {
		checkError = func(branch *ast.IfStmt, err types.Object) bool {
			return u.ErrorTest(branch.Cond, err) && u.readError(ep, branch, w, base, false)
		}
		branch, ok := body[4].(*ast.IfStmt)
		if !ok {
			return false
		}
		test := binding.Assign(branch.Init, token.DEFINE, 1)
		if test == nil || !u.Method(binding.Call(test.Rhs[0], 0), rows, "Err") || !checkError(branch, u.Object(test.Lhs[0])) {
			return false
		}
		response, ok := reply.JSON(u.Package, body[5:], w)
		if !ok || ep.ContentType != response.MediaType(base) {
			return false
		}
		ep.Status = response.Status
		result = response.Value
	}
	check, ok := body[0].(*ast.IfStmt)
	if !ok || check.Init != nil || !checkError(check, err) {
		return false
	}
	closeRows, ok := body[1].(*ast.DeferStmt)
	if !ok || !u.Method(binding.Call(closeRows.Call, 0), rows, "Close") {
		return false
	}
	init := binding.Assign(body[2], token.DEFINE, 1)
	if init == nil {
		return false
	}
	list := u.Object(init.Lhs[0])
	if !u.emptySlice(init.Rhs[0]) || !u.Same(result, list) {
		return false
	}
	slice, ok := list.Type().(*types.Slice)
	if !ok {
		return false
	}
	loop, ok := body[3].(*ast.ForStmt)
	if !ok || loop.Init != nil || loop.Post != nil || !u.Method(binding.Call(loop.Cond, 0), rows, "Next") || len(loop.Body.List) != 3 {
		return false
	}
	steps := loop.Body.List
	item := u.record(steps[0])
	if item == nil || !types.Identical(slice.Elem(), item.Type()) {
		return false
	}
	check, ok = steps[1].(*ast.IfStmt)
	if !ok {
		return false
	}
	a := binding.Assign(check.Init, token.DEFINE, 1)
	if a == nil || !checkError(check, u.Object(a.Lhs[0])) {
		return false
	}
	scan := binding.Call(a.Rhs[0], -1)
	if !u.Method(scan, rows, "Scan") || !u.fields(ep, item, scan.Args) {
		return false
	}
	push := binding.Assign(steps[2], token.ASSIGN, 1)
	if push == nil || !u.Same(push.Lhs[0], list) {
		return false
	}
	add := binding.Call(push.Rhs[0], 2)
	return add != nil && u.Same(add.Fun, types.Universe.Lookup("append")) && u.Same(add.Args[0], list) && u.Same(add.Args[1], item)
}

func (u *reader) errorReturn(branch *ast.IfStmt, err, writer, w types.Object) bool {
	if branch.Else != nil || !u.ErrorTest(branch.Cond, err) || len(branch.Body.List) != 2 {
		return false
	}
	c := binding.Statement(branch.Body.List[0], 3)
	ret, ok := branch.Body.List[1].(*ast.ReturnStmt)
	return ok && len(ret.Results) == 0 && c != nil && u.Same(c.Fun, writer) && u.Same(c.Args[0], w) && u.Same(c.Args[1], types.Universe.Lookup("nil")) && u.Same(c.Args[2], err)
}

func (u *reader) jsonWriter(ep *endpoint.Spec, fn types.Object) bool {
	f := u.Function(fn)
	if f == nil || f.Body == nil || len(f.Body.List) != 3 {
		return false
	}
	args := u.Params(f.Type, "writer", "any", "error")
	if args == nil {
		return false
	}
	w, value, err := args[0], args[1], args[2]
	body := f.Body.List
	ep.ContentType = reply.ContentType(u.Package, body[0], w)
	if ep.ContentType == "" || !u.Same(reply.Encoded(u.Package, body[2], w), value) {
		return false
	}
	missing, ok := body[1].(*ast.IfStmt)
	if !ok || missing.Init != nil {
		return false
	}
	if !u.missingTest(missing.Cond, err) {
		return false
	}
	failure, ok := missing.Else.(*ast.IfStmt)
	if !ok || failure.Init != nil || failure.Else != nil || !u.ErrorTest(failure.Cond, err) {
		return false
	}
	ep.MissingStatus, ep.Missing = u.errorReply(missing.Body.List, w, value)
	ep.FailureStatus, ep.Failure = u.errorReply(failure.Body.List, w, value)
	return ep.MissingStatus != 0 && ep.FailureStatus >= 400
}

func (u *reader) errorReply(body []ast.Stmt, w, value types.Object) (int, any) {
	if len(body) != 2 {
		return 0, nil
	}
	code := reply.Status(u.Package, body[0], w)
	a := binding.Assign(body[1], token.ASSIGN, 1)
	if code == 0 || code == 204 || code == 304 || a == nil || !u.Same(a.Lhs[0], value) {
		return 0, nil
	}
	data, ok := reply.Literal(u.Package, a.Rhs[0])
	if !ok {
		return 0, nil
	}
	return code, data
}

func (u *reader) missingTest(expr ast.Expr, err types.Object) bool {
	if cmp, ok := ast.Unparen(expr).(*ast.BinaryExpr); ok {
		return cmp.Op == token.EQL && u.Same(cmp.X, err) && u.Symbol(cmp.Y, "database/sql", "ErrNoRows")
	}
	test := binding.Call(expr, 2)
	return test != nil && u.Symbol(test.Fun, "errors", "Is") && u.Same(test.Args[0], err) && u.Symbol(test.Args[1], "database/sql", "ErrNoRows")
}

func (u *reader) replyHeader(body []ast.Stmt, w types.Object) (string, []ast.Stmt) {
	if len(body) > 0 {
		if base := reply.ContentType(u.Package, body[0], w); base != "" {
			return base, body[1:]
		}
	}
	// net/http sniffs an ordinary JSON response as plain text.
	return "text/plain; charset=utf-8", body
}

// Every error path must be representable. Reject distinct query, scan and
// iteration errors if the target's single failure response cannot express them.
func (u *reader) readError(ep *endpoint.Spec, branch *ast.IfStmt, w types.Object, base string, missing bool) bool {
	statements := branch.Body.List
	if branch.Else != nil || len(statements) < 2 {
		return false
	}
	ret, ok := statements[len(statements)-1].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 0 {
		return false
	}
	response, ok := reply.JSON(u.Package, statements[:len(statements)-1], w)
	if !ok || (ep.ContentType != "" && ep.ContentType != response.MediaType(base)) {
		return false
	}
	ep.ContentType = response.MediaType(base)
	data, ok := reply.Literal(u.Package, response.Value)
	if !ok {
		return false
	}
	if missing {
		ep.MissingStatus, ep.Missing = response.Status, data
		return true
	}
	if response.Status < 400 {
		return false
	}
	if ep.FailureStatus != 0 {
		return response.Status == ep.FailureStatus && reflect.DeepEqual(data, ep.Failure)
	}
	ep.FailureStatus, ep.Failure = response.Status, data
	return true
}

func (u *reader) inlineRow(ep *endpoint.Spec, body []ast.Stmt, w, item, err types.Object) bool {
	base, body := u.replyHeader(body, w)
	for len(body) >= 2 {
		branch, ok := body[0].(*ast.IfStmt)
		if !ok || branch.Init != nil {
			return false
		}
		missing := ep.MissingStatus == 0 && u.missingTest(branch.Cond, err)
		if (!missing && !u.ErrorTest(branch.Cond, err)) || !u.readError(ep, branch, w, base, missing) {
			return false
		}
		body = body[1:]
		if missing {
			continue
		}
		if ep.MissingStatus == 0 {
			ep.MissingStatus, ep.Missing = ep.FailureStatus, ep.Failure
		}
		success, ok := reply.JSON(u.Package, body, w)
		if !ok || !u.Same(success.Value, item) || ep.ContentType != success.MediaType(base) {
			return false
		}
		ep.Status = success.Status
		return true
	}
	return false
}
