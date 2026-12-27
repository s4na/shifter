package gohandler

import (
	"go/ast"
	"go/constant"
	"go/types"
)

// ResultHandler is for partial flows only. A wrapper selects policy and
// translates a pair of return values into an HTTP response. Neither part
// can be inferred from the handler's signature.
func (s *Package) ResultHandler(expr ast.Expr) (Handler, bool, bool) {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	if !ok || len(call.Args) != 2 || call.Ellipsis.IsValid() {
		return Handler{}, false, false
	}
	fn, wrapper := s.Function(call.Args[0]), s.Function(call.Fun)
	if fn == nil || wrapper == nil || fn.Body == nil || wrapper.Body == nil ||
		fn.Type.TypeParams != nil || wrapper.Type.TypeParams != nil ||
		wrapper.Type.Params.NumFields() != 2 || wrapper.Type.Results.NumFields() != 1 ||
		!s.Symbol(wrapper.Type.Results.List[0].Type, "net/http", "HandlerFunc") {
		return Handler{}, false, false
	}
	sig, ok := s.Info.TypeOf(call.Fun).(*types.Signature)
	policy, known := s.Info.Types[call.Args[1]]
	if !ok || sig.Variadic() || sig.Params().Len() != 2 ||
		!types.Identical(sig.Params().At(1).Type(), types.Typ[types.Bool]) ||
		!known || policy.Value == nil || policy.Value.Kind() != constant.Bool || !types.Identical(policy.Type, types.Typ[types.Bool]) {
		return Handler{}, false, false
	}
	if _, ok := sig.Params().At(0).Type().Underlying().(*types.Signature); !ok {
		return Handler{}, false, false
	}
	t := s.Info.TypeOf(call.Args[0])
	if t == nil || !types.AssignableTo(t, sig.Params().At(0).Type()) {
		return Handler{}, false, false
	}
	results := fn.Type.Results
	if results.NumFields() != 2 || len(results.List) != 2 || len(results.List[0].Names) != 0 || len(results.List[1].Names) != 0 ||
		!s.Same(results.List[0].Type, types.Universe.Lookup("any")) || !s.Same(results.List[1].Type, types.Universe.Lookup("error")) {
		return Handler{}, false, false
	}
	fields := fn.Type.Params.List
	if len(fields) != 3 || len(fields[0].Names) != 1 || len(fields[1].Names) != 1 || len(fields[2].Names) != 1 {
		return Handler{}, false, false
	}
	ptr, ok := ast.Unparen(fields[1].Type).(*ast.StarExpr)
	if !ok || !s.Symbol(fields[0].Type, "net/http", "ResponseWriter") || !s.Symbol(ptr.X, "net/http", "Request") {
		return Handler{}, false, false
	}
	h := Handler{Body: fn.Body, Writer: s.Info.Defs[fields[0].Names[0]], Request: s.Info.Defs[fields[1].Names[0]], Extra: fields[2]}
	if fn.Recv != nil && len(fn.Recv.List[0].Names) == 1 {
		h.Receiver = s.Info.Defs[fn.Recv.List[0].Names[0]]
	}
	return h, constant.BoolVal(policy.Value), h.Writer != nil && h.Request != nil
}

// ResultPair accepts two explicit expressions or a verified call returning
// a pair. Keep evaluation of both expressions in the same result hook.
func (s *Package) ResultPair(stmt *ast.ReturnStmt) bool {
	if len(stmt.Results) != 1 {
		return len(stmt.Results) == 2
	}
	call, ok := ast.Unparen(stmt.Results[0]).(*ast.CallExpr)
	if !ok || s.Function(call.Fun) == nil {
		return false
	}
	pair, ok := s.Info.TypeOf(call).(*types.Tuple)
	return ok && pair.Len() == 2 && types.Identical(pair.At(1).Type(), types.Universe.Lookup("error").Type())
}
