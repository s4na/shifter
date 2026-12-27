// Package registration walks Go route registrations in startup order.
package registration

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"

	"github.com/s4na/shifter/internal/routes/registration/internal/reachability"
	"github.com/s4na/shifter/internal/routes/servermux"
)

// Plan can be walked repeatedly while its syntax and type information
// remain unchanged. Every walk uses its own bindings and expansion budget.
type Plan struct {
	graph  *reachability.Graph
	info   *types.Info
	server servermux.Link
}

// Analyze indexes registration calls using Defs, Uses, Types and InitOrder.
// The caller may leave external dependencies unresolved.
func Analyze(files []*ast.File, info *types.Info) *Plan {
	return &Plan{graph: reachability.Analyze(files, info), info: info, server: servermux.Find(files, info)}
}

const expansionLimit = 100_000

// Site holds a registration after argument binding, before validation of
// the handler and pattern. Router is empty when identity is uncertain.
type Site struct {
	Node            ast.Node
	Handler         ast.Expr
	Pattern, Router string
	LocalMethod     bool
}

type walker struct {
	plan      *Plan
	visit     func(Site)
	issue     func(ast.Node, string)
	active    map[*ast.FuncDecl]bool
	receivers map[types.Object]string
	steps     int
}

// Walk visits registrations in startup order. The callbacks receive sites
// and diagnostics as encountered, so the caller can add its own checks
// without reordering diagnostics or keeping all expanded sites in memory.
func (p *Plan) Walk(visit func(Site), issue func(ast.Node, string)) {
	g := walker{
		plan: p, visit: visit, issue: issue,
		active:    map[*ast.FuncDecl]bool{},
		receivers: map[types.Object]string{},
	}
	for _, d := range p.graph.Diagnostics {
		issue(d.Node, d.Reason)
	}
	// Startup calls retain their individual arguments and receiver, even
	// if another caller reaches the same helper only conditionally.
	for _, call := range p.graph.Initializers {
		if lit, ok := ast.Unparen(call.Fun).(*ast.FuncLit); ok {
			g.invokeLiteral(lit, call, nil)
		} else if fn := g.plan.graph.Helper(call); fn != nil {
			g.invoke(fn, call, nil)
		}
	}
	for i, fn := range p.graph.Roots {
		if i == 1 {
			g.issue(fn, "independent registration functions; order between them is unknown")
		}
		g.walk(fn, nil)
	}
	for _, fn := range p.graph.Candidates {
		if _, seen := g.active[fn]; !seen {
			g.issue(fn, "unresolved registration call chain")
		}
	}
}

// A package can initialize unrelated values with function literals. Only
// analyze control flow and consume the expansion budget for route setup.
func (g *walker) canRegister(lit *ast.FuncLit) bool {
	found := false
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok && g.plan.graph.Reaches(c) {
			found = true
		}
		return !found
	})
	return found
}

// Retain candidates after a guard for explicit partial generation only.
// One issue at the first exit covers all later registrations in this function.
// Returns inside handler literals belong to a separate control flow.
func (g *walker) checkExits(body *ast.BlockStmt, fatal map[*ast.CallExpr]bool) {
	var exit ast.Node
	warned := false
	ast.Inspect(body, func(node ast.Node) bool {
		if warned {
			return false
		}
		switch n := node.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			if exit == nil {
				exit = n
			}
		case *ast.BranchStmt:
			if exit == nil && n.Tok == token.GOTO {
				exit = n
			}
		case *ast.CallExpr:
			if id, ok := ast.Unparen(n.Fun).(*ast.Ident); ok && id.Name == "panic" && exit == nil && !fatal[n] {
				exit = n
			}
			lit, immediate := ast.Unparen(n.Fun).(*ast.FuncLit)
			if exit != nil && n.Pos() > exit.End() && (g.plan.graph.Reaches(n) || immediate && g.canRegister(lit)) {
				g.issue(exit, "early exit can skip subsequent registrations in this function")
				warned = true
			}
		}
		return true
	})
}

func (g *walker) walk(fn *ast.FuncDecl, env bindings) {
	if _, seen := g.active[fn]; !seen {
		g.checkExits(fn.Body, g.startupGuards(fn))
	}
	if g.active[fn] {
		g.issue(fn, "recursive registration call")
		return
	}
	g.active[fn] = true
	if env == nil {
		env = bindings{}
	}
	g.block(fn.Body, env)
	g.active[fn] = false
}

// The same declaration can create a new router on each call or iteration.
// Key local bindings by the traversal step, keeping passed-in routers separate
// from allocations. Treat aliases conservatively when their source is unclear.
func (g *walker) localBindings(stmt ast.Stmt) {
	record := func(id *ast.Ident) {
		if obj := g.plan.info.Defs[id]; obj != nil {
			g.receivers[obj] = fmt.Sprintf("%d@%d", obj.Pos(), g.steps)
		}
	}
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		if s.Tok == token.DEFINE {
			for _, lhs := range s.Lhs {
				if id, ok := lhs.(*ast.Ident); ok {
					record(id)
				}
			}
		}
	case *ast.DeclStmt:
		if decl, ok := s.Decl.(*ast.GenDecl); ok && decl.Tok == token.VAR {
			for _, spec := range decl.Specs {
				for _, id := range spec.(*ast.ValueSpec).Names {
					record(id)
				}
			}
		}
	}
}

func (g *walker) block(block *ast.BlockStmt, env bindings) {
	for _, stmt := range block.List {
		g.steps++
		if g.steps > expansionLimit {
			if g.steps == expansionLimit+1 {
				g.issue(stmt, "registration expansion limit reached")
			}
			return
		}
		g.localBindings(stmt)
		if server := g.plan.server; stmt == server.Statement {
			g.invoke(server.Factory, server.Call, env)
			continue
		}
		if call := directCall(stmt); call != nil && g.dispatch(call, env) {
			continue
		}
		switch s := stmt.(type) {
		case *ast.BlockStmt:
			g.block(s, env)
			continue
		case *ast.RangeStmt:
			if g.expand(s, env) {
				continue
			}
		case *ast.AssignStmt:
			g.bindValues(s, env)
		}
		g.unsupported(stmt)
	}
}

// Only a direct call can stand in for the entire statement. A nested
// registration in one of its arguments remains an unsupported expression.
func (g *walker) dispatch(call *ast.CallExpr, env bindings) bool {
	lit, _ := ast.Unparen(call.Fun).(*ast.FuncLit)
	fn := g.plan.graph.Helper(call)
	direct := reachability.IsRegistration(call)
	if lit == nil && fn == nil && !direct {
		return false
	}
	for _, arg := range call.Args {
		g.unsupported(arg)
	}
	switch {
	case lit != nil:
		g.invokeLiteral(lit, call, env)
	case direct:
		g.register(call, env)
	default:
		g.invoke(fn, call, env)
	}
	return true
}

func (g *walker) bindValues(s *ast.AssignStmt, env bindings) {
	if s.Tok != token.DEFINE || len(s.Lhs) != len(s.Rhs) {
		return
	}
	for i, x := range s.Lhs {
		id, ok := x.(*ast.Ident)
		if !ok {
			continue
		}
		obj := g.plan.info.Defs[id]
		if obj == nil || g.plan.graph.Written(obj) {
			continue
		}
		if str, ok := literal(g.plan.info, s.Rhs[i], env); ok {
			env[obj] = str
		}
	}
}

func (g *walker) unsupported(node ast.Node) {
	ast.Inspect(node, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok && g.plan.graph.Reaches(c) {
			g.issue(c, "registration in an unsupported control flow or expression")
		}
		return true
	})
}

func directCall(stmt ast.Stmt) *ast.CallExpr {
	var expr ast.Expr
	switch s := stmt.(type) {
	case *ast.ExprStmt:
		expr = s.X
	case *ast.AssignStmt:
		if len(s.Rhs) == 1 {
			expr = s.Rhs[0]
		}
	case *ast.ReturnStmt:
		if len(s.Results) == 1 {
			expr = s.Results[0]
		}
	}
	call, _ := expr.(*ast.CallExpr)
	return call
}

func (g *walker) invoke(fn *ast.FuncDecl, c *ast.CallExpr, env bindings) {
	if server := g.plan.server; fn == server.Factory && c != server.Call {
		g.issue(c, "separate call to HTTP server router factory")
		return
	}
	sig := g.plan.info.Defs[fn.Name].Type().(*types.Signature)
	if recv := sig.Recv(); recv != nil {
		sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
		if !ok {
			g.issue(c, "unresolved method receiver")
			return
		}
		g.receivers[recv] = g.receiver(sel.X)
	}
	g.walk(fn, g.arguments(sig, c, env))
}

func (g *walker) invokeLiteral(lit *ast.FuncLit, c *ast.CallExpr, env bindings) {
	if !g.canRegister(lit) {
		return
	}
	sig, ok := g.plan.info.TypeOf(lit).(*types.Signature)
	if !ok {
		g.unsupported(lit)
		return
	}
	g.checkExits(lit.Body, nil)
	args := g.arguments(sig, c, env)
	for binding, value := range env {
		args[binding] = value
	}
	g.block(lit.Body, args)
}

func (g *walker) arguments(sig *types.Signature, c *ast.CallExpr, env bindings) bindings {
	args := bindings{}
	for i, x := range c.Args {
		if i >= sig.Params().Len() {
			break
		}
		arg := sig.Params().At(i)
		g.receivers[arg] = g.receiver(x)
		if v, ok := literal(g.plan.info, x, env); ok && !g.plan.graph.Written(arg) {
			args[arg] = v
		}
	}
	return args
}

func (g *walker) expand(r *ast.RangeStmt, env bindings) bool {
	lit, ok := r.X.(*ast.CompositeLit)
	if !ok || r.Tok != token.DEFINE {
		return false
	}
	typ, ok := lit.Type.(*ast.ArrayType)
	if !ok || typ.Len != nil {
		return false
	}
	elem, ok := typ.Elt.(*ast.Ident)
	if !ok || elem.Name != "string" {
		return false
	}
	id, ok := r.Value.(*ast.Ident)
	if !ok || g.plan.info.Defs[id] == nil || g.plan.graph.Written(g.plan.info.Defs[id]) {
		return false
	}
	// A conditional exit can skip some or all of the registrations.
	exits := false
	ast.Inspect(r.Body, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.BranchStmt, *ast.ReturnStmt:
			exits = true
		}
		return !exits
	})
	if exits {
		return false
	}
	var values []string
	for _, x := range lit.Elts {
		value, ok := literal(g.plan.info, x, env)
		if !ok {
			return false
		}
		values = append(values, value)
	}
	for _, v := range values {
		if g.steps > expansionLimit {
			break
		}
		env[g.plan.info.Defs[id]] = v
		g.block(r.Body, env)
	}
	return true
}

func (g *walker) register(c *ast.CallExpr, env bindings) {
	if len(c.Args) != 2 {
		g.issue(c, "expected a pattern and handler")
		return
	}
	pattern, ok := literal(g.plan.info, c.Args[0], env)
	if !ok {
		g.issue(c, "dynamic route pattern")
		return
	}
	g.visit(Site{
		Node: c, Handler: c.Args[1], Pattern: pattern,
		Router:      g.receiver(ast.Unparen(c.Fun).(*ast.SelectorExpr).X),
		LocalMethod: g.plan.graph.Resolved(c),
	})
}
