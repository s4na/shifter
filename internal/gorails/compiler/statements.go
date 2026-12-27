package compiler

import (
	"go/ast"
	"go/token"
)

func (w *writer) block(b *ast.BlockStmt) {
	for _, s := range b.List {
		w.statement(s)
	}
}

func (w *writer) statement(s ast.Stmt) {
	switch n := s.(type) {
	case nil, *ast.EmptyStmt:
	case *ast.BlockStmt:
		w.block(n)
	case *ast.ExprStmt:
		w.line(w.expr(n.X))
	case *ast.DeclStmt:
		w.declaration(n)
	case *ast.AssignStmt:
		w.assign(n.Lhs, n.Rhs, n.Tok)
	case *ast.IncDecStmt:
		loc := w.address(n.X, w.capture)
		op := token.ADD
		if n.Tok == token.DEC {
			op = token.SUB
		}
		w.line(loc.write(w.binary(op, loc.read, "1", n.X)))
	case *ast.ReturnStmt:
		vals := w.results
		if len(n.Results) > 0 {
			vals = w.values(n.Results, len(n.Results))
		}
		switch len(vals) {
		case 0:
			w.line("return nil")
		case 1:
			w.line("return " + vals[0])
		default:
			w.line("return [" + join(vals) + "]")
		}
	case *ast.IfStmt:
		w.statement(n.Init)
		w.open("if " + w.expr(n.Cond))
		w.block(n.Body)
		if n.Else != nil {
			w.next("else")
			w.statement(n.Else)
		}
		w.end()
	case *ast.RangeStmt:
		w.rangeLoop(n)
	case *ast.ForStmt:
		if n.Post != nil {
			w.Reject(n, "loop post statement")
		}
		w.statement(n.Init)
		cond := "true"
		if n.Cond != nil {
			cond = w.expr(n.Cond)
		}
		w.open("while " + cond)
		w.block(n.Body)
		w.end()
	case *ast.DeferStmt:
		w.line(w.deferred + " << " + w.call(n.Call, true))
	case *ast.BranchStmt:
		if n.Label != nil {
			w.Reject(n, "label")
		}
		switch n.Tok {
		case token.BREAK:
			w.line("break")
		case token.CONTINUE:
			w.line("next")
		default:
			w.Reject(n, "unsupported branch")
		}
	default:
		w.Reject(n, "unsupported statement")
	}
}

func (w *writer) rangeLoop(n *ast.RangeStmt) {
	key, val := w.fresh(), w.fresh()
	w.open(ruby("pairs", w.expr(n.X)) + ".each do |" + key + ", " + val + "|")
	keyType, typ := w.RangeTypes(n.X)
	if n.Key != nil {
		if id, ok := n.Key.(*ast.Ident); ok && n.Tok == token.DEFINE {
			w.Bind(id, keyType)
		}
		w.line(w.address(n.Key, w.capture).write(key))
	}
	if n.Value != nil {
		if id, ok := n.Value.(*ast.Ident); ok && n.Tok == token.DEFINE {
			w.Bind(id, typ)
		}
		if typ != "" {
			val = ruby("copy_value", val, quote(typ))
		}
		w.line(w.address(n.Value, w.capture).write(val))
	}
	w.block(n.Body)
	w.end()
}
