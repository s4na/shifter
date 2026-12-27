// Package outcomes recognizes values returned to Go wrapper functions.
// It never assigns a status code or interprets the meaning of the fields.
package outcomes

import (
	"go/ast"
	"go/constant"
	"go/types"
	"unicode/utf8"

	"github.com/s4na/shifter/internal/routes/gohandler"
)

type Failure struct {
	Type   string         `json:"type"`
	Fields map[string]any `json:"fields"`
}

// Record accepts positional, side-effect-free literals of a package-level
// error type. Unknown conversions and pointer receivers remain manual.
func Record(p *gohandler.Package, ret *ast.ReturnStmt) *Failure {
	if len(ret.Results) != 2 || !p.Same(ret.Results[0], types.Universe.Lookup("nil")) {
		return nil
	}
	lit, ok := ast.Unparen(ret.Results[1]).(*ast.CompositeLit)
	if !ok || len(lit.Elts) == 0 || len(lit.Elts) > 8 {
		return nil
	}
	name, ok := lit.Type.(*ast.Ident)
	if !ok {
		return nil
	}
	t, ok := p.Info.TypeOf(lit).(*types.Named)
	if !ok || p.Info.Uses[name] != t.Obj() || t.Obj().Pkg() == nil || t.Obj().Parent() != t.Obj().Pkg().Scope() ||
		!types.Implements(t, types.Universe.Lookup("error").Type().Underlying().(*types.Interface)) {
		return nil
	}
	fields, ok := t.Underlying().(*types.Struct)
	if !ok || fields.NumFields() != len(lit.Elts) {
		return nil
	}
	out := Failure{Type: name.Name, Fields: map[string]any{}}
	for i, expr := range lit.Elts {
		f := fields.Field(i)
		v := p.Info.Types[expr].Value
		if v == nil || f.Name() == "_" || f.Embedded() {
			return nil
		}
		switch f.Type() {
		case types.Typ[types.String]:
			if v.Kind() != constant.String || !utf8.ValidString(constant.StringVal(v)) {
				return nil
			}
			out.Fields[f.Name()] = constant.StringVal(v)
		case types.Typ[types.Int]:
			if v.Kind() != constant.Int {
				return nil
			}
			n, ok := constant.Int64Val(v)
			if !ok || int64(int32(n)) != n {
				return nil
			}
			out.Fields[f.Name()] = n
		case types.Typ[types.Bool]:
			if v.Kind() != constant.Bool {
				return nil
			}
			out.Fields[f.Name()] = constant.BoolVal(v)
		default:
			return nil
		}
	}
	return &out
}

// Forward matches a single return of the exact error the caller just
// compared with nil. The caller selects the non-nil branch.
func Forward(p *gohandler.Package, stmt *ast.IfStmt) bool {
	if len(stmt.Body.List) != 1 {
		return false
	}
	ret, ok := stmt.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 2 || !p.Same(ret.Results[0], types.Universe.Lookup("nil")) {
		return false
	}
	id, ok := ast.Unparen(ret.Results[1]).(*ast.Ident)
	if !ok {
		return false
	}
	obj, ok := p.Object(id).(*types.Var)
	if !ok || !types.Identical(obj.Type(), types.Universe.Lookup("error").Type()) {
		return false
	}
	cond := ast.Unparen(stmt.Cond)
	if n, ok := cond.(*ast.UnaryExpr); ok {
		cond = ast.Unparen(n.X)
	}
	cmp, ok := cond.(*ast.BinaryExpr)
	return ok && (p.Same(cmp.X, obj) || p.Same(cmp.Y, obj))
}
