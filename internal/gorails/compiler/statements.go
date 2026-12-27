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
		w.forLoop(n)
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

// A Ruby block gives body declarations fresh bindings. Go 1.22 also
// creates a copy of each init variable before running the next post.
func (w *writer) forLoop(n *ast.ForStmt) {
	w.statement(n.Init)
	turn := w.fresh()
	w.open("0.step do |" + turn + "|")
	var carry, current []string
	if init, ok := n.Init.(*ast.AssignStmt); ok && init.Tok == token.DEFINE {
		for _, target := range init.Lhs {
			id, ok := target.(*ast.Ident)
			if !ok || id.Name == "_" {
				continue
			}
			prev, next := w.local(id), w.fresh()
			w.variables[id.Obj] = next
			carry, current = append(carry, prev), append(current, next)
			w.line(next + " = " + ruby("copy_value", prev, quote(w.Result(id, 0))))
		}
	}
	if n.Post != nil {
		w.open("unless " + turn + ".zero?")
		w.statement(n.Post)
		w.end()
	}
	if n.Cond != nil {
		w.line("break unless " + w.expr(n.Cond))
	}
	if len(carry) > 0 {
		w.open("begin")
	}
	w.block(n.Body)
	if len(carry) > 0 {
		w.next("ensure")
		w.line(join(carry) + " = " + join(current))
		w.end()
	}
	w.end()
}

func (w *writer) rangeLoop(n *ast.RangeStmt) {
	key, val := w.fresh(), w.fresh()
	iter := ruby("pairs", w.expr(n.X)) + ".each"
	blank, _ := n.Value.(*ast.Ident)
	if n.Value == nil || blank != nil && blank.Name == "_" {
		if size := w.script.ArrayLength(n.X); size != "" {
			iter = size + ".times"
		}
	}
	w.open(iter + " do |" + key + ", " + val + "|")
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
