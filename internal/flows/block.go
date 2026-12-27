package flows

import (
	"fmt"
	"go/ast"

	"github.com/s4na/shifter/internal/flows/iteration"
)

// Preserve lexical order. Runs of opaque statements are a single hook.
// A hook ending a path must return the complete Rack response, even for
// a bare Go return. Falling through a branch continues in its parent.
func (b *builder) block(list []ast.Stmt, depth int) ([]Step, bool, error) {
	if depth > 24 {
		return nil, false, fmt.Errorf("branch nesting limit reached")
	}
	var steps []Step
	var pending []ast.Stmt
	falls := true
	flush := func(kind string) {
		if len(pending) > 0 {
			steps = append(steps, b.opaque(kind, pending))
			pending = nil
		}
	}
	for i := 0; i < len(list); i++ {
		stmt := list[i]
		if !falls {
			return nil, false, fmt.Errorf("statements after a terminal branch")
		}
		switch n := stmt.(type) {
		case *ast.ReturnStmt:
			if len(n.Results) != 0 {
				return nil, false, fmt.Errorf("unexpected return value")
			}
			if len(pending) == 0 {
				pending = []ast.Stmt{n}
			}
			flush("finish")
			falls = false
		case *ast.DeferStmt:
			flush("run")
			steps = append(steps, Step{Op: "defer", Key: b.hook("defer", n.Pos(), n.End(), "")})
		case *ast.RangeStmt:
			flush("run")
			loop, err := b.loop(n, depth)
			if err != nil {
				return nil, false, err
			}
			steps = append(steps, loop)
		case *ast.IfStmt:
			if n.Init != nil {
				if !simple(n.Init) {
					return nil, false, fmt.Errorf("unsupported if initializer")
				}
				pending = append(pending, n.Init)
			}
			var previous ast.Stmt
			if len(pending) > 0 {
				previous = pending[len(pending)-1]
			}
			test, ok := b.comparison(n.Cond, previous)
			if !ok || test.Op == "method" {
				flush("run")
			}
			if ok {
				b.automatic++
				if test.Op != "method" {
					test.Key = b.hook(test.Op, pending[0].Pos(), previous.End(), test.Result)
					pending = nil
				}
			} else {
				test = Step{Op: "predicate", Key: b.hook("predicate", n.Cond.Pos(), n.Cond.End(), "")}
			}
			b.branches++
			branch, fallthroughPossible, err := b.branchesOf(test, n, depth)
			if err != nil {
				return nil, false, err
			}
			b.responder(n, branch)
			b.check(n, branch)
			steps = append(steps, branch)
			falls = fallthroughPossible
		default:
			if !simple(stmt) {
				return nil, false, fmt.Errorf("unsupported statement in handler")
			}
			key := b.at(stmt.Pos())
			if !b.known[key] {
				pending = append(pending, stmt)
				continue
			}
			flush("run")
			b.automatic++
			b.flow.Replies = append(b.flow.Replies, key)
			steps = append(steps, Step{Op: "reply", Key: key})
			falls = false
			if i+1 < len(list) {
				if ret, ok := list[i+1].(*ast.ReturnStmt); ok && len(ret.Results) == 0 {
					i++
				}
			}
		}
	}
	if depth == 0 && len(pending) > 0 {
		flush("finish")
		falls = false
	} else {
		flush("run")
	}
	return steps, falls, nil
}

func (b *builder) branchesOf(test Step, stmt *ast.IfStmt, depth int) (Step, bool, error) {
	then, left, err := b.block(stmt.Body.List, depth+1)
	if err != nil {
		return Step{}, false, err
	}
	test.Then = then
	var alt []ast.Stmt
	switch x := stmt.Else.(type) {
	case nil:
		return test, true, nil
	case *ast.BlockStmt:
		alt = x.List
	case *ast.IfStmt:
		alt = []ast.Stmt{x}
	default:
		return Step{}, false, fmt.Errorf("unsupported else branch")
	}
	other, right, err := b.block(alt, depth+1)
	test.Else = other
	return test, left || right, err
}

func simple(stmt ast.Stmt) bool {
	switch stmt.(type) {
	case *ast.AssignStmt, *ast.ExprStmt, *ast.DeclStmt:
		return true
	}
	return false
}

func (b *builder) opaque(kind string, pending []ast.Stmt) Step {
	key := b.hook(kind, pending[0].Pos(), pending[len(pending)-1].End(), "")
	if kind == "finish" && len(pending) == 1 {
		if render := b.render(pending[0]); render != nil {
			b.flow.Hooks[len(b.flow.Hooks)-1].Render = render
			b.automatic++
		}
	}
	return Step{Op: kind, Key: key}
}

// A return exits the entire handler, but the next statement after the
// loop is always reachable when the range has no elements.
func (b *builder) loop(n *ast.RangeStmt, depth int) (Step, error) {
	header := iteration.Parse(b.Package, n)
	if header == nil {
		return Step{}, fmt.Errorf("unsupported range declaration or variable mutation")
	}
	b.branches++
	b.automatic++
	if rows := iteration.MatchRows(b.Package, n, header); rows != nil {
		return Step{Op: "rows", Key: b.hook("rows", n.Pos(), n.End(), ""), Rows: rows}, nil
	}
	step := Step{Op: "range", Key: b.at(n.Pos()), Range: header}
	if header.Strings == nil {
		b.hook("range", n.Pos(), n.X.End(), "")
	}
	body, _, err := b.block(n.Body.List, depth+1)
	step.Then = body
	return step, err
}
