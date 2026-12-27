package row

import (
	"go/ast"
	"go/token"
	"go/types"
)

// Destination is a checked field in Scan order. For a wrapper around a
// field address, the caller must supply both initialization and conversion.
type Destination struct {
	Position int    `json:"position"`
	Field    string `json:"field"`
	Kind     string `json:"kind"`
}

func (s scanner) destinations(scan *ast.CallExpr, target types.Object) []Destination {
	record, ok := target.Type().Underlying().(*types.Struct)
	if !ok {
		return nil
	}
	fields := map[types.Object]bool{}
	for i := 0; i < record.NumFields(); i++ {
		field := record.Field(i)
		if !field.Embedded() {
			fields[field] = true
		}
	}
	var out []Destination
	for i, arg := range scan.Args {
		x := ast.Unparen(arg)
		kind := ""
		if wrapper, ok := x.(*ast.CompositeLit); ok {
			if len(wrapper.Elts) != 1 || wrapper.Type == nil {
				return nil
			}
			switch ast.Unparen(wrapper.Type).(type) {
			case *ast.Ident, *ast.SelectorExpr:
			default:
				return nil
			}
			x = ast.Unparen(wrapper.Elts[0])
			if kv, ok := x.(*ast.KeyValueExpr); ok {
				x = ast.Unparen(kv.Value)
			}
			kind = "custom"
		}
		address, ok := x.(*ast.UnaryExpr)
		if !ok || address.Op != token.AND {
			return nil
		}
		member, ok := ast.Unparen(address.X).(*ast.SelectorExpr)
		if !ok || s.Object(member.X) != target {
			return nil
		}
		field := s.Object(member)
		if !fields[field] {
			return nil
		}
		delete(fields, field)
		if kind == "" {
			switch field.Type() {
			case types.Typ[types.Int64], types.Typ[types.Int]:
				kind = "int64"
			case types.Typ[types.String]:
				kind = "string"
			default:
				return nil
			}
		}
		out = append(out, Destination{Position: i + 1, Field: member.Sel.Name, Kind: kind})
	}
	return out
}
