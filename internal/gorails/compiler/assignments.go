package compiler

import (
	"go/ast"
	"go/token"
	"strings"

	"github.com/s4na/shifter/internal/gorails/compiler/model"
	"github.com/s4na/shifter/internal/gorails/compiler/schema"
)

type location struct {
	read  string
	write func(string) string
}

func (w *writer) address(e ast.Expr, capture func(string) string) location {
	switch n := ast.Unparen(e).(type) {
	case *ast.Ident:
		name := w.local(n)
		return location{name, func(value string) string { return name + " = " + value }}
	case *ast.SelectorExpr:
		// A struct value stays at the same address when overwritten. A
		// pointer receiver, however, must be evaluated exactly once now.
		var base string
		if typ := w.Underlying(w.Result(n.X, 0)); typ != "" && !strings.HasPrefix(typ, "*") {
			base = w.reference(n.X)
		} else {
			base = w.expr(n.X)
		}
		key := quote(n.Sel.Name)
		recv := ruby("deref", capture(ruby("field_owner", base, key)))
		return location{ruby("get", recv, key), func(value string) string { return ruby("put", recv, key, value) }}
	case *ast.IndexExpr:
		// A pointer into an array follows its storage even when the whole
		// array is replaced. A slice instead retains its old backing store.
		owner := w.expr
		if schema.FixedArray(w.Underlying(w.Result(n.X, 0))) {
			owner = w.reference
		}
		recv, key := capture(owner(n.X)), capture(w.expr(n.Index))
		return location{ruby("index", recv, key), func(value string) string { return ruby("store", recv, key, value) }}
	case *ast.StarExpr:
		ptr := capture(w.expr(n.X))
		return location{ruby("deref", ptr), func(value string) string { return ruby(ptr+".write.call", value) }}
	}
	w.Reject(e, "unknown assignment target")
	return location{}
}

func (w *writer) reference(e ast.Expr) string {
	var vars, values []string
	loc := w.address(e, func(x string) string {
		name := w.fresh()
		vars = append(vars, name)
		values = append(values, x)
		return name
	})
	typ := "nil"
	if t := w.Result(e, 0); t != "" {
		typ = quote(t)
	}
	ref := ruby("Ref.new", "-> { "+loc.read+" }", "->(val) { "+loc.write("val")+" }", typ)
	if len(vars) == 0 {
		return ref
	}
	return "(->(" + join(vars) + ") { " + ref + " }).call(" + join(values) + ")"
}

func (w *writer) capture(x string) string {
	name := w.fresh()
	w.line(name + " = " + x)
	return name
}

func (w *writer) values(rhs []ast.Expr, count int) []string {
	if len(rhs) == 1 && count == 2 {
		switch x := ast.Unparen(rhs[0]).(type) {
		case *ast.IndexExpr:
			return []string{w.index("index_pair", x)}
		case *ast.TypeAssertExpr:
			return []string{ruby("check_type", w.expr(x.X), quote(w.Type(x.Type)))}
		}
	}
	out := make([]string, len(rhs))
	for i, x := range rhs {
		out[i] = w.expr(x)
		if typ := w.Result(x, 0); w.CopyByValue(typ) {
			out[i] = ruby("copy_value", out[i], quote(typ))
		}
	}
	return out
}

// Go assignments evaluate the addressing operands and right-hand side
// before performing any of the stores (left to right).
func (w *writer) assign(lhs, rhs []ast.Expr, op token.Token) {
	slots := make([]location, len(lhs))
	temps := make([]string, len(lhs))
	for i, x := range lhs {
		slots[i] = w.address(x, w.capture)
		temps[i] = w.fresh()
	}
	if op != token.ASSIGN && op != token.DEFINE {
		if len(rhs) != 1 || len(lhs) != 1 {
			w.Reject(lhs[0], "compound assignment")
		}
		kind := op - token.ADD_ASSIGN + token.ADD
		w.line(slots[0].write(w.binary(kind, slots[0].read, w.expr(rhs[0]), lhs[0])))
		return
	}
	if len(rhs) != 1 && len(rhs) != len(lhs) {
		w.Reject(lhs[0], "unbalanced assignment")
	}
	values := w.values(rhs, len(lhs))
	w.line(join(temps) + " = " + join(values))
	for i, x := range lhs {
		if id, ok := x.(*ast.Ident); ok && op == token.DEFINE {
			if len(rhs) == 1 {
				w.Bind(id, w.Result(rhs[0], i))
			} else {
				w.Bind(id, w.Result(rhs[i], 0))
			}
		}
		w.line(slots[i].write(temps[i]))
	}
}

func (w *writer) declaration(n *ast.DeclStmt) {
	d, ok := n.Decl.(*ast.GenDecl)
	if !ok || (d.Tok != token.CONST && d.Tok != token.VAR) {
		w.Reject(n, "local declaration")
	}
	for _, spec := range d.Specs {
		v := spec.(*ast.ValueSpec)
		var lhs []ast.Expr
		for _, id := range v.Names {
			lhs = append(lhs, id)
		}
		if len(v.Values) > 0 {
			w.assign(lhs, v.Values, token.DEFINE)
		}
		for _, id := range v.Names {
			if v.Type != nil {
				typ := w.Type(v.Type)
				w.Bind(id, typ)
				if len(v.Values) == 0 {
					w.line(w.local(id) + " = " + ruby("zero", quote(typ)))
				}
			} else if len(v.Values) == 0 {
				w.Reject(v, "implicit constant")
			}
		}
	}
}

// Go implicitly takes the address of an addressable value when selecting
// a pointer method. A method value binds its receiver at selection time.
func (w *writer) methodReceiver(sel *ast.SelectorExpr) (string, string) {
	typ := w.Result(sel.X, 0)
	owner := strings.TrimPrefix(typ, "*")
	decl := w.Functions[model.Key{Owner: owner, Name: sel.Sel.Name}]
	if owner == "" || decl == nil {
		return "", ""
	}
	if _, pointer := ast.Unparen(decl.Recv.List[0].Type).(*ast.StarExpr); pointer {
		if typ == owner {
			return owner, w.reference(sel.X)
		}
		return owner, w.expr(sel.X)
	}
	return owner, ruby("copy_value", ruby("deref", w.expr(sel.X)), quote(owner))
}
