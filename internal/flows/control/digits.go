package control

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"

	"github.com/s4na/shifter/internal/routes/gohandler"
)

// Match an ASCII digit scan. The length guard must precede both byte
// reads. A changed index, additional effect or reordered test needs review.
func digits(p *gohandler.Package, loop *ast.ForStmt) bool {
	if loop.Init != nil || loop.Post != nil || loop.Cond == nil || len(loop.Body.List) != 1 {
		return false
	}
	increment, ok := loop.Body.List[0].(*ast.IncDecStmt)
	if !ok || increment.Tok != token.INC {
		return false
	}
	cursor, ok := p.Object(increment.X).(*types.Var)
	if !ok || !p.Same(increment.X, cursor) || !types.Identical(cursor.Type(), types.Typ[types.Int]) {
		return false
	}
	end, ok := pair(loop.Cond, token.LAND)
	if !ok {
		return false
	}
	start, ok := pair(end.X, token.LAND)
	if !ok {
		return false
	}
	bound, ok := pair(start.X, token.LSS)
	if !ok || !p.Same(bound.X, cursor) {
		return false
	}
	length, ok := ast.Unparen(bound.Y).(*ast.CallExpr)
	if !ok || len(length.Args) != 1 || length.Ellipsis.IsValid() || !p.Same(length.Fun, types.Universe.Lookup("len")) {
		return false
	}
	source, ok := p.Object(length.Args[0]).(*types.Var)
	if !ok || !p.Same(length.Args[0], source) || !byteSequence(source.Type()) {
		return false
	}
	ascii := func(x ast.Expr, op token.Token, want int64) bool {
		cmp, ok := pair(x, op)
		if !ok {
			return false
		}
		read, ok := ast.Unparen(cmp.X).(*ast.IndexExpr)
		if !ok || !p.Same(read.X, source) || !p.Same(read.Index, cursor) {
			return false
		}
		v := p.Info.Types[cmp.Y].Value
		if v == nil || v.Kind() != constant.Int {
			return false
		}
		got, ok := constant.Int64Val(v)
		return ok && got == want
	}
	return ascii(start.Y, token.GEQ, '0') && ascii(end.Y, token.LEQ, '9')
}

func pair(e ast.Expr, op token.Token) (*ast.BinaryExpr, bool) {
	binary, ok := ast.Unparen(e).(*ast.BinaryExpr)
	return binary, ok && binary.Op == op
}

func byteSequence(t types.Type) bool {
	switch typ := t.Underlying().(type) {
	case *types.Basic:
		return typ.Kind() == types.String
	case *types.Slice:
		return types.Identical(typ.Elem(), types.Typ[types.Byte])
	}
	return false
}
