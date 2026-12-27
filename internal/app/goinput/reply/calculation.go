package reply

import (
	"go/ast"
	"go/types"
	"slices"
	"strconv"
	"strings"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/goinput/binding"
	"github.com/s4na/shifter/internal/formula"
)

// Calculation accepts a complete path guard followed by a JSON map response.
// Do not infer purity from a function's name, output type or call site.
func Calculation(u *binding.Package, h binding.Handler) *endpoint.Spec {
	g := ParseGuard(u, h, h.Body.List)
	if g == nil || !g.NewError || h.Route.Method != "GET" {
		return nil
	}
	reply, ok := JSON(u, h.Body.List[2:], h.Writer)
	if !ok {
		return nil
	}
	lit, ok := ast.Unparen(reply.Value).(*ast.CompositeLit)
	if !ok {
		return nil
	}
	typ, ok := u.Info.TypeOf(lit).(*types.Map)
	if !ok || !types.Identical(typ.Key(), types.Typ[types.String]) {
		return nil
	}
	allowed := map[types.Type]bool{types.Typ[types.Int64]: true, types.Typ[types.Bool]: true}
	if iface, ok := types.Unalias(typ.Elem()).(*types.Interface); !ok || !iface.Empty() {
		if !allowed[typ.Elem()] {
			return nil
		}
	}
	spec := &endpoint.Spec{Route: h.Route, Kind: endpoint.GoCalculation, Status: reply.Status,
		ContentType: reply.MediaType("text/plain; charset=utf-8"), PathChecks: []endpoint.PathCheck{g.Check}}
	for _, field := range lit.Elts {
		pair, ok := field.(*ast.KeyValueExpr)
		if !ok {
			return nil
		}
		name, ok := u.String(pair.Key)
		if !ok {
			return nil
		}
		result := formula.Field{Name: name}
		if !compile(u, pair.Value, g.Value, true, 0, &result.Steps) {
			return nil
		}
		spec.Calculation = append(spec.Calculation, result)
	}
	slices.SortFunc(spec.Calculation, func(a, b formula.Field) int { return strings.Compare(a.Name, b.Name) })
	if spec.Validate() != nil {
		return nil
	}
	return spec
}

// Limit source nesting as well as emitted work. A helper takes the captured
// value directly and returns a single expression without calls or writes.
func compile(u *binding.Package, node ast.Expr, input types.Object, helper bool, depth int, steps *[]string) bool {
	if depth > 63 || len(*steps) >= 63 {
		return false
	}
	node = ast.Unparen(node)
	if u.Same(node, input) {
		*steps = append(*steps, "x")
		return true
	}
	if n, ok := Integer(u, node); ok {
		*steps = append(*steps, strconv.FormatInt(n, 10))
		return true
	}
	if b, ok := node.(*ast.BinaryExpr); ok {
		if !compile(u, b.X, input, helper, depth+1, steps) || !compile(u, b.Y, input, helper, depth+1, steps) {
			return false
		}
		*steps = append(*steps, b.Op.String())
		return true
	}
	c := binding.Call(node, 1)
	if !helper || c == nil || !u.Same(c.Args[0], input) {
		return false
	}
	f := u.Function(u.Object(c.Fun))
	if f == nil || f.Recv != nil || f.Body == nil || len(f.Body.List) != 1 || f.Type.TypeParams != nil ||
		len(f.Type.Params.List) != 1 || f.Type.Results == nil || f.Type.Results.NumFields() != 1 {
		return false
	}
	arg := f.Type.Params.List[0]
	out := f.Type.Results.List[0].Type
	if len(arg.Names) != 1 || !u.Same(arg.Type, types.Universe.Lookup("int64")) ||
		!(u.Same(out, types.Universe.Lookup("int64")) || u.Same(out, types.Universe.Lookup("bool"))) {
		return false
	}
	ret, ok := f.Body.List[0].(*ast.ReturnStmt)
	return ok && len(ret.Results) == 1 && compile(u, ret.Results[0], u.Info.Defs[arg.Names[0]], false, depth+1, steps)
}
