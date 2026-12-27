package gojson

import (
	"encoding/json"
	"go/ast"
	"go/constant"
	"go/types"
	"reflect"
	"unicode/utf8"
)

// Inspect accepts only fully specified anonymous structs. A named type may
// customize its JSON encoding, and embedded fields change name resolution.
func Inspect(info *types.Info, expr ast.Expr) Object {
	lit, ok := ast.Unparen(expr).(*ast.CompositeLit)
	if !ok {
		return nil
	}
	if _, ok := lit.Type.(*ast.StructType); !ok {
		return nil
	}
	typ, ok := info.TypeOf(lit).(*types.Struct)
	if !ok || typ.NumFields() != len(lit.Elts) {
		return nil
	}
	values := map[string]ast.Expr{}
	for i, elem := range lit.Elts {
		if kv, ok := elem.(*ast.KeyValueExpr); ok {
			name, ok := kv.Key.(*ast.Ident)
			if !ok {
				return nil
			}
			values[name.Name] = kv.Value
		} else {
			values[typ.Field(i).Name()] = elem
		}
	}
	object := make(Object, typ.NumFields())
	for i := range object {
		member := typ.Field(i)
		value := values[member.Name()]
		if !member.Exported() || member.Embedded() || value == nil {
			return nil
		}
		name := member.Name()
		if tag := typ.Tag(i); tag != "" {
			key, ok := reflect.StructTag(tag).Lookup("json")
			if !ok {
				return nil
			}
			if key != "" {
				name = key
			}
		}
		out := Field{Name: name}
		t, ok := types.Unalias(member.Type()).(*types.Basic)
		if !ok {
			return nil
		}
		if t.Kind() == types.String && utcNow(info, value) {
			out.UTC = true
		} else {
			out.Literal = scalar(t, info.Types[value].Value)
			if out.Literal == nil {
				return nil
			}
		}
		object[i] = out
	}
	if !object.Valid() {
		return nil
	}
	return object
}

func scalar(t *types.Basic, v constant.Value) json.RawMessage {
	if v == nil {
		return nil
	}
	switch {
	case t.Kind() == types.String && v.Kind() == constant.String:
		s := constant.StringVal(v)
		if utf8.ValidString(s) {
			data, _ := json.Marshal(s)
			return data
		}
	case t.Kind() == types.Bool && v.Kind() == constant.Bool, t.Info()&types.IsInteger != 0 && v.Kind() == constant.Int:
		return json.RawMessage(v.ExactString())
	}
	return nil
}

func timeSymbol(info *types.Info, expr ast.Expr, name string) bool {
	sel, ok := ast.Unparen(expr).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	id, ok := ast.Unparen(sel.X).(*ast.Ident)
	if !ok {
		return false
	}
	pkg, ok := info.Uses[id].(*types.PkgName)
	return ok && pkg.Imported().Path() == "time"
}

func utcNow(info *types.Info, e ast.Expr) bool {
	format, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || format.Ellipsis.IsValid() || len(format.Args) != 1 || !timeSymbol(info, format.Args[0], "RFC3339") {
		return false
	}
	method, ok := ast.Unparen(format.Fun).(*ast.SelectorExpr)
	if !ok || method.Sel.Name != "Format" {
		return false
	}
	utc, ok := ast.Unparen(method.X).(*ast.CallExpr)
	if !ok || len(utc.Args) != 0 {
		return false
	}
	method, ok = ast.Unparen(utc.Fun).(*ast.SelectorExpr)
	if !ok || method.Sel.Name != "UTC" {
		return false
	}
	now, ok := ast.Unparen(method.X).(*ast.CallExpr)
	return ok && len(now.Args) == 0 && timeSymbol(info, now.Fun, "Now")
}
