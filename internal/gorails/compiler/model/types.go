package model

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"

	"github.com/s4na/shifter/internal/gorails/compiler/diagnostic"
	"github.com/s4na/shifter/internal/gorails/compiler/schema"
	"github.com/s4na/shifter/internal/gorails/compiler/signature"
)

func (p *Program) Type(e ast.Expr) string {
	if e == nil {
		return ""
	}
	switch n := ast.Unparen(e).(type) {
	case *ast.Ident:
		p.Describe(n.Name)
		return n.Name
	case *ast.StarExpr:
		return "*" + p.Type(n.X)
	case *ast.Ellipsis:
		return "[]" + p.Type(n.Elt)
	case *ast.ArrayType:
		typ := p.types.ArrayType(n.Len, p.Type(n.Elt))
		if typ == "" {
			p.Reject(n, "unsupported fixed array size")
		}
		return typ
	case *ast.MapType:
		key := p.Type(n.Key)
		if schema.FixedArray(p.Underlying(key)) {
			p.Reject(n, "unsupported array map key")
		}
		return "map[" + key + "]" + p.Type(n.Value)
	case *ast.SelectorExpr:
		pkg := p.Package(n.X, true)
		if pkg == "" {
			p.Reject(n, "unknown type qualifier")
		}
		return pkg + "." + n.Sel.Name
	case *ast.StructType:
		if id := p.anonymous[n]; id != "" {
			return id
		}
		id := "@struct" + strconv.Itoa(len(p.anonymous))
		p.anonymous[n] = id
		p.define(id, n)
		return id
	case *ast.FuncType:
		return "func"
	case *ast.InterfaceType:
		if len(n.Methods.List) == 0 {
			return "any"
		}
	}
	p.Reject(e, "unhandled type")
	return ""
}

func (p *Program) Describe(name string) {
	if underlying := p.Named[name]; underlying != nil && p.types[name] == nil {
		p.define(name, underlying)
	}
}

func (p *Program) define(name string, e ast.Expr) {
	// Falling back to field-based conversion could reveal a field that a
	// custom marshaler suppresses. SQL adapters also rely on these hooks.
	for _, method := range []string{"MarshalJSON", "UnmarshalJSON", "MarshalText", "UnmarshalText", "Scan", "Value"} {
		if fn := p.Functions[Key{Owner: name, Name: method}]; fn != nil {
			p.Reject(fn, "custom JSON, text or database conversion")
		}
	}
	r := &schema.Record{}
	p.types[name] = r
	st, ok := e.(*ast.StructType)
	if !ok {
		r.Alias = p.Type(e)
		return
	}
	for _, decl := range st.Fields.List {
		var tag string
		if decl.Tag != nil {
			tag = text(decl.Tag.Value)
		}
		r.Add(decl.Names, p.Type(decl.Type), tag)
	}
}

func (p *Program) Descriptors() string { return p.types.Descriptors() }

func (p *Program) Underlying(name string) string {
	typ, err := p.types.Underlying(name)
	if err != nil {
		panic(diagnostic.Issue{Reason: err.Error()})
	}
	return typ
}

func (p *Program) Element(typ string) string {
	t := p.Underlying(typ)
	if base, pointer := strings.CutPrefix(t, "*"); pointer && schema.FixedArray(p.Underlying(base)) {
		t = p.Underlying(base)
	}
	if strings.HasPrefix(t, "[") || strings.HasPrefix(t, "map[") {
		return t[strings.IndexByte(t, ']')+1:]
	}
	return ""
}

func (p *Program) RangeTypes(e ast.Expr) (string, string) {
	t := p.Underlying(p.Result(e, 0))
	if base, pointer := strings.CutPrefix(t, "*"); pointer && schema.FixedArray(p.Underlying(base)) {
		p.Reject(e, "unsupported pointer array range")
	}
	if t == "string" {
		return "int", "rune"
	}
	if rest, ok := strings.CutPrefix(t, "map["); ok {
		key, val, _ := strings.Cut(rest, "]")
		return key, val
	}
	return "int", p.Element(t)
}

func (p *Program) Bind(id *ast.Ident, typ string) {
	if id.Obj != nil && typ != "" {
		if id.Obj.Kind == ast.Var {
			switch typ {
			case untyped:
				typ = "int"
			case untypedRune:
				typ = "rune"
			}
		}
		p.locals[id.Obj] = typ
	}
}

func (p *Program) Field(typ, key string) string {
	field, err := p.types.Field(typ, key)
	if err != nil {
		panic(diagnostic.Issue{Reason: err.Error()})
	}
	return field
}

func (p *Program) LocalSignature(id *ast.Ident) *ast.FuncType {
	switch src := signature.Source(id).(type) {
	case *ast.FuncType:
		return src
	case *ast.FuncLit:
		return src.Type
	case *ast.Ident:
		if fn := p.Functions[Key{Name: src.Name}]; fn != nil {
			return fn.Type
		}
		sig, _ := ast.Unparen(p.Named[src.Name]).(*ast.FuncType)
		return sig
	case *ast.SelectorExpr:
		key := Key{strings.TrimPrefix(p.Result(src.X, 0), "*"), src.Sel.Name}
		if key.Owner != "" && p.Functions[key] != nil {
			return p.Functions[key].Type
		}
	}
	return nil
}

func (p *Program) Result(e ast.Expr, pos int) string {
	switch n := ast.Unparen(e).(type) {
	case *ast.BasicLit:
		switch n.Kind {
		case token.CHAR:
			return untypedRune
		case token.INT:
			return untyped
		case token.STRING:
			return "string"
		}
	case *ast.BinaryExpr:
		return arithmeticType(n.Op, p.Result(n.X, 0), p.Result(n.Y, 0))
	case *ast.Ident:
		if t := p.locals[n.Obj]; t != "" {
			return t
		}
		if v := p.Values[n.Name]; v != nil && !p.Local(n) {
			return p.constantType(n, v)
		}
	case *ast.CompositeLit:
		return p.Type(n.Type)
	case *ast.SelectorExpr:
		return p.Field(p.Result(n.X, 0), n.Sel.Name)
	case *ast.IndexExpr:
		container := p.Underlying(p.Result(n.X, 0))
		if container == "string" {
			return "byte"
		}
		return p.Element(container)
	case *ast.UnaryExpr:
		if n.Op == token.AND {
			return "*" + p.Result(n.X, 0)
		}
		return p.Result(n.X, 0)
	case *ast.StarExpr:
		return strings.TrimPrefix(p.Result(n.X, 0), "*")
	case *ast.TypeAssertExpr:
		if pos == 0 {
			return p.Type(n.Type)
		}
	case *ast.CallExpr:
		var sig *ast.FuncType
		switch fun := ast.Unparen(n.Fun).(type) {
		case *ast.FuncLit:
			sig = fun.Type
		case *ast.ArrayType:
			return p.Type(fun)
		case *ast.Ident:
			if p.Local(fun) {
				sig = p.LocalSignature(fun)
				break
			}
			if p.IsConversion(fun.Name) {
				p.Describe(fun.Name)
				return fun.Name
			}
			if fun.Name == "len" {
				return "int"
			}
			if fun.Name == "append" && len(n.Args) > 0 {
				return p.Result(n.Args[0], 0)
			}
			if fun.Name == "min" || fun.Name == "max" {
				t := untyped
				for _, arg := range n.Args {
					t = arithmeticType(token.ADD, t, p.Result(arg, 0))
				}
				return t
			}
			if (fun.Name == "make" || fun.Name == "new") && len(n.Args) > 0 {
				if fun.Name == "new" {
					return "*" + p.Type(n.Args[0])
				}
				return p.Type(n.Args[0])
			}
			if decl := p.Functions[Key{Name: fun.Name}]; decl != nil {
				sig = decl.Type
			}
		case *ast.SelectorExpr:
			results := signature.PackageResults(p.Package(fun.X, true), fun.Sel.Name)
			if pos >= 0 && pos < len(results) {
				return results[pos]
			}
			key := Key{strings.TrimPrefix(p.Result(fun.X, 0), "*"), fun.Sel.Name}
			if key.Owner != "" && p.Functions[key] != nil {
				sig = p.Functions[key].Type
			}
		}
		if sig != nil && sig.Results != nil {
			for _, f := range sig.Results.List {
				pos -= max(1, len(f.Names))
				if pos < 0 {
					return p.Type(f.Type)
				}
			}
		}
	}
	return ""
}

// Unnamed structs and arrays need the same copy semantics as named values.
func (p *Program) CopyByValue(typ string) bool {
	return p.Named[typ] != nil || strings.HasPrefix(typ, "@struct") || schema.FixedArray(typ)
}

// EachStruct visits only types reached by the emitter, including anonymous values.
func (p *Program) EachStruct(visit func(*ast.StructType)) {
	for name := range p.types {
		if st, ok := p.Named[name].(*ast.StructType); ok {
			visit(st)
		}
	}
	for st := range p.anonymous {
		visit(st)
	}
}
