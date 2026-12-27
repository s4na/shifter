package compiler

import (
	"go/ast"
	"go/constant"
	"go/token"
	"slices"
	"strconv"
	"strings"

	"github.com/s4na/shifter/internal/gorails/compiler/model"
)

func (w *writer) expr(e ast.Expr) string {
	switch n := ast.Unparen(e).(type) {
	case *ast.BasicLit:
		if n.Kind == token.STRING {
			s, err := strconv.Unquote(n.Value)
			if err != nil {
				w.Reject(n, "invalid literal")
			}
			return quote(s)
		}
		v := constant.MakeFromLiteral(n.Value, n.Kind, 0)
		if v.Kind() == constant.Int {
			return v.ExactString()
		}
	case *ast.Ident:
		if w.Local(n) {
			return w.local(n)
		}
		if w.Values[n.Name] != nil {
			return w.script.Constant(n, w.expr)
		}
		if w.Functions[model.Key{Name: n.Name}] != nil {
			return ruby("global", quote(n.Name))
		}
		if n.Name == "true" || n.Name == "false" || n.Name == "nil" {
			return n.Name
		}
	case *ast.SelectorExpr:
		if pkg := w.Package(n.X, false); pkg != "" {
			w.CheckPackageValue(pkg, n)
			return ruby("package_value", quote(pkg), quote(n.Sel.Name))
		}
		w.CheckTemplate(n, nil)
		if owner, receiver := w.methodReceiver(n); owner != "" {
			return ruby("method_value", quote(owner), receiver, quote(n.Sel.Name))
		}
		if w.Result(n, 0) == "" {
			w.CheckSQL(n, nil)
		}
		return ruby("get", w.expr(n.X), quote(n.Sel.Name))
	case *ast.TypeAssertExpr:
		check := ruby("check_type", w.expr(n.X), quote(w.Type(n.Type)))
		return "(->(pair) { raise Unsupported unless pair.last; pair.first }).call(" + check + ")"
	case *ast.IndexExpr:
		return w.index("index", n)
	case *ast.CallExpr:
		return w.call(n, false)
	case *ast.FuncLit:
		return w.function(nil, n.Type, n.Body)
	case *ast.CompositeLit:
		return w.composite(n, w.Type(n.Type))
	case *ast.StarExpr:
		return ruby("deref", w.expr(n.X))
	case *ast.BinaryExpr:
		return w.binary(n.Op, w.expr(n.X), w.expr(n.Y), n)
	case *ast.UnaryExpr:
		switch n.Op {
		case token.AND:
			if lit, literal := ast.Unparen(n.X).(*ast.CompositeLit); literal {
				return w.composite(lit, "*"+w.Type(lit.Type))
			}
			return w.reference(n.X)
		case token.NOT:
			return "(!" + w.expr(n.X) + ")"
		case token.SUB, token.ADD:
			return w.bounded("("+n.Op.String()+w.expr(n.X)+")", n)
		case token.XOR:
			return w.bounded("(~"+w.expr(n.X)+")", n)
		}
	}
	w.Reject(e, "unsupported expression")
	return ""
}

func (w *writer) bounded(value string, expr ast.Expr) string {
	typ := w.IntegerWidth(expr)
	if typ == "" {
		return value
	}
	return ruby("bounded_integer", value, quote(typ))
}

func (w *writer) binary(op token.Token, x, y string, n ast.Expr) string {
	var result string
	switch op {
	case token.EQL, token.NEQ, token.LEQ, token.GEQ, token.LSS, token.GTR, token.LAND, token.LOR:
		return "(" + x + " " + op.String() + " " + y + ")"
	case token.QUO:
		result = ruby("divide", x, y)
	case token.REM:
		result = "(" + x + ").remainder(" + y + ")"
	case token.AND_NOT:
		result = "(" + x + " & ~(" + y + "))"
	case token.SHL, token.SHR:
		// Keep a large runtime shift from allocating huge Ruby integers.
		// A shift of 64 already removes all bits of a machine integer.
		limit := "64"
		if w.IntegerWidth(n) == "" {
			limit = "512"
		}
		count := "(->(n) { raise Unsupported if n < 0; [n," + limit + "].min }).call(" + y + ")"
		result = "(" + x + " " + op.String() + " " + count + ")"
	case token.ADD, token.SUB, token.MUL, token.AND, token.OR, token.XOR:
		result = "(" + x + " " + op.String() + " " + y + ")"
	default:
		w.Reject(n, "unsupported operator")
	}
	return w.bounded(result, n)
}

func (w *writer) index(fn string, n *ast.IndexExpr) string {
	args := []string{w.expr(n.X), w.expr(n.Index)}
	if typ := w.Result(n.X, 0); strings.HasPrefix(w.Underlying(typ), "map[") {
		args = append(args, quote(typ))
	}
	return ruby(fn, args...)
}

func (w *writer) composite(lit *ast.CompositeLit, typ string) string {
	// An elided element in []*T{{...}} has the same storage as &T{...}.
	if base, pointer := strings.CutPrefix(typ, "*"); pointer {
		return ruby("new_reference", quote(base), w.composite(lit, base))
	}
	if typ == "" {
		w.Reject(lit, "missing composite type")
	}
	var pairs []string
	element := w.Element(typ)
	for _, item := range lit.Elts {
		key := "nil"
		if pair, ok := item.(*ast.KeyValueExpr); ok {
			item = pair.Value
			if element == "" {
				id, ok := pair.Key.(*ast.Ident)
				if !ok {
					w.Reject(pair, "unsupported field")
				}
				key = quote(id.Name)
			} else {
				key = w.expr(pair.Key)
			}
		}
		var value string
		if inner, ok := item.(*ast.CompositeLit); ok && inner.Type == nil {
			value = w.composite(inner, element)
		} else {
			value = w.expr(item)
		}
		pairs = append(pairs, "["+key+", "+value+"]")
	}
	return ruby("literal", quote(typ), "["+join(pairs)+"]")
}

func (w *writer) arguments(c *ast.CallExpr, lower func(ast.Expr) string) []string {
	var args []string
	for _, arg := range c.Args {
		args = append(args, lower(arg))
	}
	expand := len(args) == 1 && !c.Ellipsis.IsValid() && w.Expands(c.Args[0])
	if fn, ok := ast.Unparen(c.Fun).(*ast.Ident); ok && fn.Name == "append" && !w.Local(fn) {
		if len(args) == 0 || c.Ellipsis.IsValid() && len(args) != 2 || w.Functions[model.Key{Name: "append"}] != nil {
			w.Reject(c, "expected a built-in slice append")
		}
		if expand {
			// Evaluate the nested call once before separating its result list.
			return []string{"*(->(xs) { [xs.first, " + quote(w.Result(c.Args[0], 0)) + ", xs.drop(1)] }).call(" + args[0] + ")"}
		}
		// Ruby splats a byte string as a single item. Preserve the source
		// slice for append(dst, src...) and wrap individual items instead.
		items := "[" + join(args[1:]) + "]"
		if c.Ellipsis.IsValid() {
			items = args[1]
		}
		return []string{args[0], quote(w.Result(c.Args[0], 0)), items}
	}
	if expand {
		args[0] = "*" + args[0]
	} else if i := len(args) - 1; c.Ellipsis.IsValid() && i >= 0 {
		// Go callees receive the original slice. Library adapters instead
		// take individual arguments, even when the slice is a byte string.
		if f, selector := ast.Unparen(c.Fun).(*ast.SelectorExpr); selector {
			owner := strings.TrimPrefix(w.Result(f.X, 0), "*")
			method := owner != "" && w.Functions[model.Key{Owner: owner, Name: f.Sel.Name}] != nil
			if w.Package(f.X, false) != "" || !method && w.Underlying(w.Result(f, 0)) != "func" {
				args[i] = "*" + ruby("spread_values", args[i])
				return args
			}
		}
		args[i] = ruby("VariadicSlice.new", args[i])
	}
	return args
}

// Defers evaluate the receiver and arguments immediately. A fresh binding
// per invocation prevents later assignments or loop iterations changing them.
func (w *writer) call(c *ast.CallExpr, deferCall bool) string {
	var vars, values []string
	capture := func(v string) string {
		if !deferCall {
			return v
		}
		name := w.fresh()
		vars, values = append(vars, name), append(values, v)
		return name
	}
	lower := func(x ast.Expr) string { return capture(w.expr(x)) }
	argument := func(x ast.Expr) string {
		v := w.expr(x)
		if deferCall {
			// Capture the value now. Waiting for the callee's parameter binding
			// would let later writes to a struct change the deferred argument.
			v = ruby("copy_value", v, quote(w.Result(x, 0)))
		}
		return capture(v)
	}
	var fn string
	var prefix []string
	switch f := ast.Unparen(c.Fun).(type) {
	case *ast.Ident:
		if w.Local(f) {
			fn = lower(f) + ".call"
		} else if f.Name == "make" || f.Name == "new" {
			if len(c.Args) == 0 || deferCall {
				w.Reject(c, "invalid allocation")
			}
			args := []string{quote(w.Type(c.Args[0]))}
			if f.Name == "new" {
				if len(c.Args) != 1 {
					w.Reject(c, "expected new with one type")
				}
				return ruby("new_reference", args...)
			}
			for _, a := range c.Args[1:] {
				args = append(args, w.expr(a))
			}
			return ruby("make_value", args...)
		} else if w.IsConversion(f.Name) {
			w.Describe(f.Name)
			fn, prefix = "cast", []string{quote(f.Name)}
		} else {
			if w.Functions[model.Key{Name: f.Name}] == nil && !slices.Contains([]string{"len", "append", "min", "max", "delete"}, f.Name) {
				w.Reject(f, "unknown function")
			}
			fn, prefix = "invoke", []string{quote(""), quote(f.Name)}
		}
	case *ast.SelectorExpr:
		name := f.Sel.Name
		if pkg := w.Package(f.X, false); pkg != "" {
			if pkg == "json" && name == "RawMessage" || pkg == "http" && name == "HandlerFunc" {
				fn, prefix = "cast", []string{quote(pkg + "." + name)}
			} else {
				w.CheckPackageCall(pkg, name, c)
				if pkg == "template" {
					return "load_text_templates()"
				}
				fn, prefix = "invoke", []string{quote(pkg), quote(name)}
			}
		} else {
			w.CheckTemplate(f, c)
			if name != "Query" || len(c.Args) != 0 {
				w.CheckSQL(f, c.Args)
			}
			if owner, receiver := w.methodReceiver(f); owner != "" {
				fn, prefix = "typed_call", []string{quote(owner), capture(receiver), quote(name)}
			} else {
				fn, prefix = "call", []string{lower(f.X), quote(name)}
			}
		}
	case *ast.ArrayType, *ast.MapType:
		fn, prefix = "cast", []string{quote(w.Type(f))}
	default:
		fn = "(" + lower(c.Fun) + ").call"
	}
	text := ruby(fn, append(prefix, w.arguments(c, argument)...)...)
	if deferCall {
		return "(->(" + join(vars) + ") { -> { " + text + " } }).call(" + join(values) + ")"
	}
	return text
}
