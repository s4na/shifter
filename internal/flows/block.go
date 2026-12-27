package flows

import (
	"fmt"
	"go/ast"

	"github.com/s4na/shifter/internal/flows/iteration"
	"github.com/s4na/shifter/internal/flows/outcomes"
)

// Preserve lexical order. Runs of opaque statements are a single hook.
// A terminal hook supplies a Rack response or a pair for its wrapper.
// Falling through a branch continues in its parent.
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
		if _, ok := b.operations[stmt]; ok {
			flush("run")
			operation, err := b.operation(stmt, depth)
			if err != nil {
				return nil, false, err
			}
			steps = append(steps, operation)
			continue
		}
		switch n := stmt.(type) {
		case *ast.ReturnStmt:
			tail, err := b.terminal(n, pending)
			if err != nil {
				return nil, false, err
			}
			steps = append(steps, tail...)
			pending = nil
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
			test, consumed := b.test(n.Cond, pending, flush)
			if consumed {
				pending = nil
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
			if returned(list[i+1:]) {
				i++
			}
		}
	}
	if depth == 0 && len(pending) > 0 && b.flow.ResultOption == nil {
		flush("finish")
		falls = false
	} else {
		flush("run")
	}
	return steps, falls, nil
}

func (b *builder) terminal(n *ast.ReturnStmt, pending []ast.Stmt) ([]Step, error) {
	if b.flow.ResultOption != nil && b.ResultPair(n) {
		if failure := outcomes.Record(b.Package, n); failure != nil {
			var out []Step
			if len(pending) > 0 {
				out = append(out, b.opaque("run", pending))
			}
			return append(out, Step{Op: "failure", Failure: failure}), nil
		}
		return []Step{b.opaque("result", append(pending, n))}, nil
	}
	if len(n.Results) != 0 || b.flow.ResultOption != nil {
		return nil, fmt.Errorf("unexpected return value")
	}
	if len(pending) == 0 {
		pending = []ast.Stmt{n}
	}
	return []Step{b.opaque("finish", pending)}, nil
}

func (b *builder) operation(stmt ast.Stmt, depth int) (Step, error) {
	op := b.operations[stmt]
	step := Step{Op: op.Kind, Key: b.at(stmt.Pos()), Lookup: op.Lookup}
	if op.Kind == "cursor" {
		loop := stmt.(*ast.ForStmt)
		step.Key = b.hook("cursor", loop.Cond.Pos(), loop.Cond.End(), "")
		b.branches++
		b.automatic++
		body, _, err := b.block(loop.Body.List, depth+1)
		step.Then = body
		return step, err
	}
	if op.Kind != "lookup_value" {
		b.hook(op.Kind, stmt.Pos(), stmt.End(), "")
	}
	if op.Cancel != nil {
		if b.flow.ResultOption != nil {
			return Step{}, fmt.Errorf("cancellation requires a result")
		}
		key := b.hook("finish", op.Cancel.Pos(), op.Cancel.End(), "")
		step.Then = []Step{{Op: "finish", Key: key}}
	}
	if op.Kind == "digits" || op.Kind == "acquire" {
		b.branches++
	}
	if op.Kind != "lookup" {
		b.automatic++
	}
	return step, nil
}

func (b *builder) branchesOf(test Step, stmt *ast.IfStmt, depth int) (Step, bool, error) {
	var then []Step
	var left bool
	var err error
	if b.flow.ResultOption != nil && test.Op == "nil" && test.Not && outcomes.Forward(b.Package, stmt) {
		then = []Step{{Op: "forward"}}
	} else {
		then, left, err = b.block(stmt.Body.List, depth+1)
	}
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
	case *ast.AssignStmt, *ast.ExprStmt, *ast.DeclStmt, *ast.IncDecStmt:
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

func returned(rest []ast.Stmt) bool {
	if len(rest) == 0 {
		return false
	}
	ret, ok := rest[0].(*ast.ReturnStmt)
	return ok && len(ret.Results) == 0
}

// Only a comparison against a preceding assignment consumes pending work.
// Materialize other work before creating a hook for the condition itself.
func (b *builder) test(cond ast.Expr, pending []ast.Stmt, flush func(string)) (Step, bool) {
	var previous ast.Stmt
	if len(pending) > 0 {
		previous = pending[len(pending)-1]
	}
	test, ok := b.comparison(cond, previous)
	if ok {
		b.automatic++
	}
	if test.Result != "" {
		test.Key = b.hook(test.Op, pending[0].Pos(), previous.End(), test.Result)
		return test, true
	}
	flush("run")
	if !ok {
		test.Op = "predicate"
	}
	if test.Op != "method" {
		test.Key = b.hook(test.Op, cond.Pos(), cond.End(), "")
	}
	return test, false
}
