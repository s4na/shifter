package app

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
)

// Follow the complete query, scan and response chain. Recognizing a SELECT
// somewhere inside a handler is insufficient evidence of its HTTP behavior.
func (u *goUnit) readReply(ep *endpoint.Spec, body []ast.Stmt, w, r types.Object) bool {
	if len(body) < 2 {
		return false
	}
	if a := goAssign(body[0], token.DEFINE, 2); a != nil {
		rows, err := u.object(a.Lhs[0]), u.object(a.Lhs[1])
		if !u.query(ep, goCall(a.Rhs[0], -1), r, false) {
			return false
		}
		ep.Kind = "list"
		if len(body) == 2 {
			c := goStmt(body[1], 3)
			if c == nil || !u.same(c.Args[0], w) || !u.same(c.Args[1], rows) || !u.same(c.Args[2], err) {
				return false
			}
			f := u.funcs[u.object(c.Fun)]
			if f == nil || f.Body == nil {
				return false
			}
			args := u.params(f.Type, "writer", "rows", "error")
			return args != nil && u.rowsReply(ep, f.Body.List, args[0], args[1], args[2])
		}
		return u.rowsReply(ep, body[1:], w, rows, err)
	}

	if len(body) < 3 {
		return false
	}
	item := u.record(body[0])
	a := goAssign(body[1], token.DEFINE, 1)
	if item == nil || a == nil {
		return false
	}
	scan := goCall(a.Rhs[0], -1)
	if scan == nil || !u.fields(ep, item, scan.Args) {
		return false
	}
	method, ok := ast.Unparen(scan.Fun).(*ast.SelectorExpr)
	if !ok || method.Sel.Name != "Scan" || !u.query(ep, goCall(method.X, -1), r, true) {
		return false
	}
	ep.Kind = "one"
	err := u.object(a.Lhs[0])
	if len(body) == 3 {
		reply := goStmt(body[2], 3)
		return reply != nil && u.same(reply.Args[0], w) && u.same(reply.Args[1], item) && u.same(reply.Args[2], err) && u.jsonWriter(ep, u.object(reply.Fun))
	}
	return u.inlineRow(ep, body[2:], w, item, err)
}

func (u *goUnit) query(ep *endpoint.Spec, c *ast.CallExpr, r types.Object, one bool) bool {
	if c == nil {
		return false
	}
	sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	db := u.object(sel.X)
	if field, ok := ast.Unparen(sel.X).(*ast.SelectorExpr); ok {
		if u.object(field.X) == nil {
			return false
		}
		db = u.info.Uses[field.Sel]
	}
	if !u.db[db] {
		return false
	}
	method := "Query"
	if one {
		method = "QueryRow"
	}
	args := c.Args
	if sel.Sel.Name == method+"Context" && len(args) > 0 && u.method(goCall(args[0], 0), r, "Context") {
		args = args[1:]
	} else if sel.Sel.Name != method {
		return false
	}
	if len(args) == 0 {
		return false
	}
	sql, ok := u.str(args[0])
	if !ok {
		return false
	}

	// Reuse the SQL grammar and placeholder checks from queries.Go. Match the
	// source location and SQL text, not just a function or query name.
	pos := u.pos.PositionFor(c.Pos(), false)
	for _, q := range u.input.Queries.Queries {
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
		key := goCall(arg, 1)
		if !u.method(key, r, "PathValue") {
			return false
		}
		name, ok := u.str(key.Args[0])
		if !ok || (!slices.Contains(parts, ":"+name) && !slices.Contains(parts, "*"+name)) {
			return false
		}
		ep.Args = append(ep.Args, endpoint.Param{Name: name, Kind: "string"})
	}
	return true
}

func (u *goUnit) record(stmt ast.Stmt) types.Object {
	if a := goAssign(stmt, token.DEFINE, 1); a != nil && emptyComposite(a.Rhs[0]) {
		return u.object(a.Lhs[0])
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
	return u.info.Defs[v.Names[0]]
}

// Preserve Scan order, including when it differs from declaration order.
// A custom marshaler or a partially populated struct needs a separate adapter.
func (u *goUnit) fields(ep *endpoint.Spec, item types.Object, args []ast.Expr) bool {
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
		if !ok || !u.same(field.X, item) {
			return false
		}
		obj := u.info.Uses[field.Sel]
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

func (u *goUnit) emptySlice(e ast.Expr) bool {
	if emptyComposite(e) {
		return true
	}
	c := goCall(e, 2)
	if c == nil || !u.same(c.Fun, types.Universe.Lookup("make")) {
		return false
	}
	size := u.info.Types[c.Args[1]].Value
	return size != nil && size.Kind() == constant.Int && constant.Sign(size) == 0
}

// Both the query and every Scan must handle errors. Rows.Err must either be
// passed to the same writer or checked separately before emitting the list.
func (u *goUnit) rowsReply(ep *endpoint.Spec, body []ast.Stmt, w, rows, err types.Object) bool {
	base, body := u.replyHeader(body, w)
	if len(body) < 5 {
		return false
	}
	var result ast.Expr
	var checkError func(*ast.IfStmt, types.Object) bool
	if len(body) == 5 {
		reply := goStmt(body[4], 3)
		if reply == nil || !u.same(reply.Args[0], w) || !u.method(goCall(reply.Args[2], 0), rows, "Err") {
			return false
		}
		writer := u.object(reply.Fun)
		if !u.jsonWriter(ep, writer) {
			return false
		}
		result = reply.Args[1]
		checkError = func(branch *ast.IfStmt, err types.Object) bool {
			return u.errorReturn(branch, err, writer, w)
		}
	} else {
		checkError = func(branch *ast.IfStmt, err types.Object) bool {
			return u.errorTest(branch.Cond, err) && u.readError(ep, branch, w, base, false)
		}
		branch, ok := body[4].(*ast.IfStmt)
		if !ok {
			return false
		}
		test := goAssign(branch.Init, token.DEFINE, 1)
		if test == nil || !u.method(goCall(test.Rhs[0], 0), rows, "Err") || !checkError(branch, u.object(test.Lhs[0])) {
			return false
		}
		reply, ok := u.jsonReply(body[5:], w)
		if !ok || ep.ContentType != reply.mediaType(base) {
			return false
		}
		ep.Status = reply.status
		result = reply.value
	}
	check, ok := body[0].(*ast.IfStmt)
	if !ok || check.Init != nil || !checkError(check, err) {
		return false
	}
	closeRows, ok := body[1].(*ast.DeferStmt)
	if !ok || !u.method(goCall(closeRows.Call, 0), rows, "Close") {
		return false
	}
	init := goAssign(body[2], token.DEFINE, 1)
	if init == nil {
		return false
	}
	list := u.object(init.Lhs[0])
	if !u.emptySlice(init.Rhs[0]) || !u.same(result, list) {
		return false
	}
	slice, ok := list.Type().(*types.Slice)
	if !ok {
		return false
	}
	loop, ok := body[3].(*ast.ForStmt)
	if !ok || loop.Init != nil || loop.Post != nil || !u.method(goCall(loop.Cond, 0), rows, "Next") || len(loop.Body.List) != 3 {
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
	a := goAssign(check.Init, token.DEFINE, 1)
	if a == nil || !checkError(check, u.object(a.Lhs[0])) {
		return false
	}
	scan := goCall(a.Rhs[0], -1)
	if !u.method(scan, rows, "Scan") || !u.fields(ep, item, scan.Args) {
		return false
	}
	push := goAssign(steps[2], token.ASSIGN, 1)
	if push == nil || !u.same(push.Lhs[0], list) {
		return false
	}
	add := goCall(push.Rhs[0], 2)
	return add != nil && u.same(add.Fun, types.Universe.Lookup("append")) && u.same(add.Args[0], list) && u.same(add.Args[1], item)
}

func (u *goUnit) errorTest(e ast.Expr, err types.Object) bool {
	test, ok := ast.Unparen(e).(*ast.BinaryExpr)
	return ok && test.Op == token.NEQ && u.same(test.X, err) && u.same(test.Y, types.Universe.Lookup("nil"))
}

func (u *goUnit) errorReturn(branch *ast.IfStmt, err, writer, w types.Object) bool {
	if branch.Else != nil || !u.errorTest(branch.Cond, err) || len(branch.Body.List) != 2 {
		return false
	}
	c := goStmt(branch.Body.List[0], 3)
	ret, ok := branch.Body.List[1].(*ast.ReturnStmt)
	return ok && len(ret.Results) == 0 && c != nil && u.same(c.Fun, writer) && u.same(c.Args[0], w) && u.same(c.Args[1], types.Universe.Lookup("nil")) && u.same(c.Args[2], err)
}

func (u *goUnit) jsonWriter(ep *endpoint.Spec, fn types.Object) bool {
	f := u.funcs[fn]
	if f == nil || f.Body == nil || len(f.Body.List) != 3 {
		return false
	}
	args := u.params(f.Type, "writer", "any", "error")
	if args == nil {
		return false
	}
	w, value, err := args[0], args[1], args[2]
	body := f.Body.List
	ep.ContentType = u.contentType(body[0], w)
	if ep.ContentType == "" || !u.same(u.encoded(body[2], w), value) {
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
	if !ok || failure.Init != nil || failure.Else != nil || !u.errorTest(failure.Cond, err) {
		return false
	}
	ep.MissingStatus, ep.Missing = u.errorReply(missing.Body.List, w, value)
	ep.FailureStatus, ep.Failure = u.errorReply(failure.Body.List, w, value)
	return ep.MissingStatus != 0 && ep.FailureStatus >= 400
}

func (u *goUnit) errorReply(body []ast.Stmt, w, value types.Object) (int, any) {
	if len(body) != 2 {
		return 0, nil
	}
	code := u.status(body[0], w)
	a := goAssign(body[1], token.ASSIGN, 1)
	if code == 0 || code == 204 || code == 304 || a == nil || !u.same(a.Lhs[0], value) {
		return 0, nil
	}
	data, ok := u.literal(a.Rhs[0])
	if !ok {
		return 0, nil
	}
	return code, data
}

func (u *goUnit) missingTest(expr ast.Expr, err types.Object) bool {
	if cmp, ok := ast.Unparen(expr).(*ast.BinaryExpr); ok {
		return cmp.Op == token.EQL && u.same(cmp.X, err) && u.symbol(cmp.Y, "database/sql", "ErrNoRows")
	}
	test := goCall(expr, 2)
	return test != nil && u.symbol(test.Fun, "errors", "Is") && u.same(test.Args[0], err) && u.symbol(test.Args[1], "database/sql", "ErrNoRows")
}

func (u *goUnit) replyHeader(body []ast.Stmt, w types.Object) (string, []ast.Stmt) {
	if len(body) > 0 {
		if base := u.contentType(body[0], w); base != "" {
			return base, body[1:]
		}
	}
	// net/http sniffs an ordinary JSON response as plain text.
	return "text/plain; charset=utf-8", body
}

func (reply goJSONReply) mediaType(base string) string {
	if reply.content != "" {
		return reply.content
	}
	return base
}

// Every error path must be representable. Reject distinct query, scan and
// iteration errors if the target's single failure response cannot express them.
func (u *goUnit) readError(ep *endpoint.Spec, branch *ast.IfStmt, w types.Object, base string, missing bool) bool {
	statements := branch.Body.List
	if branch.Else != nil || len(statements) < 2 {
		return false
	}
	ret, ok := statements[len(statements)-1].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 0 {
		return false
	}
	reply, ok := u.jsonReply(statements[:len(statements)-1], w)
	if !ok || (ep.ContentType != "" && ep.ContentType != reply.mediaType(base)) {
		return false
	}
	ep.ContentType = reply.mediaType(base)
	data, ok := u.literal(reply.value)
	if !ok {
		return false
	}
	if missing {
		ep.MissingStatus, ep.Missing = reply.status, data
		return true
	}
	if reply.status < 400 {
		return false
	}
	if ep.FailureStatus != 0 {
		return reply.status == ep.FailureStatus && reflect.DeepEqual(data, ep.Failure)
	}
	ep.FailureStatus, ep.Failure = reply.status, data
	return true
}

func (u *goUnit) inlineRow(ep *endpoint.Spec, body []ast.Stmt, w, item, err types.Object) bool {
	base, body := u.replyHeader(body, w)
	for len(body) >= 2 {
		branch, ok := body[0].(*ast.IfStmt)
		if !ok || branch.Init != nil {
			return false
		}
		missing := ep.MissingStatus == 0 && u.missingTest(branch.Cond, err)
		if (!missing && !u.errorTest(branch.Cond, err)) || !u.readError(ep, branch, w, base, missing) {
			return false
		}
		body = body[1:]
		if missing {
			continue
		}
		if ep.MissingStatus == 0 {
			ep.MissingStatus, ep.Missing = ep.FailureStatus, ep.Failure
		}
		success, ok := u.jsonReply(body, w)
		if !ok || !u.same(success.value, item) || ep.ContentType != success.mediaType(base) {
			return false
		}
		ep.Status = success.status
		return true
	}
	return false
}
