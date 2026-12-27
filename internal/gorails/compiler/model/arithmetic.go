package model

import (
	"go/ast"
	"go/token"
)

// Untyped constants keep their precision until they acquire a type. An
// untyped literal in an operation with a uint8, for example, must not turn
// the result into a machine int.
const untyped = "untyped integer"
const untypedRune = "untyped rune"

func isUntyped(t string) bool { return t == untyped || t == untypedRune }

func scalarInteger(t string) bool {
	switch t {
	case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "byte", "rune", "uintptr":
		return true
	}
	return false
}

func (p *Program) IsConversion(t string) bool {
	return p.Named[t] != nil || scalarInteger(t) || t == "bool" || t == "string" || t == "any" || t == "float32" || t == "float64"
}

func arithmeticType(op token.Token, left, right string) string {
	switch op {
	case token.EQL, token.NEQ, token.LEQ, token.LSS, token.GEQ, token.GTR, token.LAND, token.LOR:
		return "bool"
	case token.SHL, token.SHR:
		if isUntyped(left) && !isUntyped(right) {
			return "int"
		}
		return left
	}
	if left == untyped && right == untypedRune {
		return right
	}
	if isUntyped(left) || left == "" {
		if !isUntyped(right) {
			return right
		}
	}
	return left
}

// IntegerWidth returns a primitive type recognized by the host. If the
// receiver is dynamic the host leaves non-integers unchanged.
func (p *Program) IntegerWidth(e ast.Expr) string {
	typ := p.Underlying(p.Result(e, 0))
	switch typ {
	case untyped, untypedRune, "string", "bool", "float32", "float64":
		return ""
	case "time.Duration":
		return "int64"
	}
	if scalarInteger(typ) {
		return typ
	}
	return "int"
}

func (p *Program) constantType(id *ast.Ident, spec *ast.ValueSpec) string {
	if spec.Type != nil {
		return p.Type(spec.Type)
	}
	for i, name := range spec.Names {
		if name.Name == id.Name && len(spec.Names) == len(spec.Values) && name.Obj != nil && name.Obj.Kind == ast.Con {
			if p.constantTypes == nil {
				p.constantTypes = make(map[*ast.Object]string)
			}
			if t, ok := p.constantTypes[name.Obj]; ok {
				if t == "@resolving" {
					p.Reject(id, "cyclic global")
				}
				return t
			}
			p.constantTypes[name.Obj] = "@resolving"
			t := p.Result(spec.Values[i], 0)
			p.constantTypes[name.Obj] = t
			return t
		}
	}
	return ""
}
