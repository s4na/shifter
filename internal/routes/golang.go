package routes

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strings"

	"github.com/s4na/shifter/internal/routes/gopattern"
	"github.com/s4na/shifter/internal/routes/registration"
	"github.com/s4na/shifter/internal/source"
)

// Go scans one Go package, in the default build context. No module lookup,
// package loading or application execution is needed.
func Go(root string) (Report, error) {
	g := goScan{pos: token.NewFileSet()}
	files, err := source.GoFiles(root, g.pos)
	if err != nil {
		return Report{}, err
	}
	g.scan(files)
	return g.Report, nil
}

const goExpansionLimit = 100_000

type goScan struct {
	Report
	pos         *token.FileSet
	info        types.Info
	plan        *registration.Plan
	active      map[*ast.FuncDecl]bool
	steps       int
	comparisons int
	mux         string
	receivers   map[types.Object]string
}

func (g *goScan) issue(n ast.Node, reason string) {
	p := g.pos.PositionFor(n.Pos(), false)
	g.Issues = append(g.Issues, Issue{File: p.Filename, Line: p.Line, Reason: reason})
}

func (g *goScan) checkPackage(files []*ast.File) {
	g.info = types.Info{
		Defs:  map[*ast.Ident]types.Object{},
		Uses:  map[*ast.Ident]types.Object{},
		Types: map[ast.Expr]types.TypeAndValue{},
	}
	conf := types.Config{Error: func(error) {}}
	conf.Check("input", g.pos, files, &g.info)
}

func (g *goScan) scan(files []*ast.File) {
	g.checkPackage(files)
	g.plan = registration.Analyze(files, &g.info)
	for _, d := range g.plan.Diagnostics {
		g.issue(d.Node, d.Reason)
	}
	g.active = map[*ast.FuncDecl]bool{}
	g.receivers = map[types.Object]string{}
	// Startup calls retain their individual arguments and receiver, even
	// if another caller reaches the same helper only conditionally.
	for _, call := range g.plan.Initializers {
		if lit, ok := ast.Unparen(call.Fun).(*ast.FuncLit); ok {
			g.invokeLiteral(lit, call, nil)
		} else if fn := g.plan.Helper(call); fn != nil {
			g.invoke(fn, call, nil)
		}
	}
	for i, fn := range g.plan.Roots {
		if i == 1 {
			g.issue(fn, "independent registration functions; order between them is unknown")
		}
		g.walk(fn, nil)
	}
	for _, fn := range g.plan.Candidates {
		if _, seen := g.active[fn]; !seen {
			g.issue(fn, "unresolved registration call chain")
		}
	}
}

// Match receiver identities across helper calls. Different instances must not
// silently turn into a single route table.
func (g *goScan) receiver(x ast.Expr) string {
	switch e := ast.Unparen(x).(type) {
	case *ast.Ident:
		obj := g.info.Uses[e]
		if g.plan.Writes[obj] {
			return ""
		}
		if name, ok := g.receivers[obj]; ok {
			return name
		}
		if pkg, ok := obj.(*types.PkgName); ok {
			return pkg.Imported().Path()
		}
		if obj != nil {
			return fmt.Sprintf("%d", obj.Pos())
		}
		return e.Name
	case *ast.SelectorExpr:
		if g.plan.FieldWrites[e.Sel.Name] {
			return ""
		}
		if prefix := g.receiver(e.X); prefix != "" {
			return prefix + "." + e.Sel.Name
		}
	}
	return ""
}

type goStrings map[types.Object]string

func (g *goScan) literal(x ast.Expr, env goStrings) (string, bool) {
	if v := g.info.Types[x].Value; v != nil && v.Kind() == constant.String {
		return constant.StringVal(v), true
	}
	switch e := ast.Unparen(x).(type) {
	case *ast.Ident:
		s, ok := env[g.info.Uses[e]]
		return s, ok
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok {
			if pkg, ok := g.info.Uses[id].(*types.PkgName); ok && pkg.Imported().Path() == "net/http" {
				switch e.Sel.Name {
				case "MethodGet", "MethodHead", "MethodPost", "MethodPut", "MethodPatch", "MethodDelete", "MethodOptions":
					return strings.ToUpper(strings.TrimPrefix(e.Sel.Name, "Method")), true
				}
			}
		}
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			a, ok := g.literal(e.X, env)
			b, ok2 := g.literal(e.Y, env)
			if ok && ok2 && len(a)+len(b) <= 8192 {
				return a + b, true
			}
		}
	}
	return "", false
}

// A package can initialize unrelated values with function literals. Only
// analyze control flow and consume the expansion budget for route setup.
func (g *goScan) canRegister(lit *ast.FuncLit) bool {
	found := false
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok && (g.plan.Reaches(c)) {
			found = true
		}
		return !found
	})
	return found
}

// Retain candidates after a guard for explicit partial generation only.
// One issue at the first exit covers all later registrations in this function.
// Returns inside handler literals belong to a separate control flow.
func (g *goScan) checkExits(body *ast.BlockStmt) {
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
			if id, ok := ast.Unparen(n.Fun).(*ast.Ident); ok && id.Name == "panic" && exit == nil {
				exit = n
			}
			lit, immediate := ast.Unparen(n.Fun).(*ast.FuncLit)
			if exit != nil && n.Pos() > exit.End() && (g.plan.Reaches(n) || immediate && g.canRegister(lit)) {
				g.issue(exit, "early exit can skip subsequent registrations in this function")
				warned = true
			}
		}
		return true
	})
}

func (g *goScan) walk(fn *ast.FuncDecl, env goStrings) {
	if _, seen := g.active[fn]; !seen {
		g.checkExits(fn.Body)
	}
	if g.active[fn] {
		g.issue(fn, "recursive registration call")
		return
	}
	g.active[fn] = true
	if env == nil {
		env = goStrings{}
	}
	g.block(fn.Body, env)
	g.active[fn] = false
}

// The same declaration can create a new router on each call or iteration.
// Key local bindings by the traversal step, keeping passed-in routers separate
// from allocations. Treat aliases conservatively when their source is unclear.
func (g *goScan) localBindings(stmt ast.Stmt) {
	record := func(id *ast.Ident) {
		if obj := g.info.Defs[id]; obj != nil {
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

func (g *goScan) block(block *ast.BlockStmt, env goStrings) {
	for _, stmt := range block.List {
		g.steps++
		if g.steps > goExpansionLimit {
			if g.steps == goExpansionLimit+1 {
				g.issue(stmt, "registration expansion limit reached")
			}
			return
		}
		g.localBindings(stmt)
		if call := directCall(stmt); call != nil {
			if lit, ok := ast.Unparen(call.Fun).(*ast.FuncLit); ok {
				for _, arg := range call.Args {
					g.unsupported(arg)
				}
				g.invokeLiteral(lit, call, env)
				continue
			}
			if fn := g.plan.Helper(call); registration.IsCall(call) || fn != nil {
				for _, x := range call.Args {
					g.unsupported(x)
				}
				if registration.IsCall(call) {
					g.register(call, env)
				} else {
					g.invoke(fn, call, env)
				}
				continue
			}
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
			if s.Tok == token.DEFINE && len(s.Lhs) == len(s.Rhs) {
				for i, x := range s.Lhs {
					if id, ok := x.(*ast.Ident); ok {
						obj := g.info.Defs[id]
						if str, ok := g.literal(s.Rhs[i], env); ok && obj != nil && !g.plan.Writes[obj] {
							env[obj] = str
						}
					}
				}
			}
		}
		g.unsupported(stmt)
	}
}

func (g *goScan) unsupported(node ast.Node) {
	ast.Inspect(node, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok && (g.plan.Reaches(c)) {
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

func (g *goScan) invoke(fn *ast.FuncDecl, c *ast.CallExpr, env goStrings) {
	sig := g.info.Defs[fn.Name].Type().(*types.Signature)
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

func (g *goScan) invokeLiteral(lit *ast.FuncLit, c *ast.CallExpr, env goStrings) {
	if !g.canRegister(lit) {
		return
	}
	sig, ok := g.info.TypeOf(lit).(*types.Signature)
	if !ok {
		g.unsupported(lit)
		return
	}
	g.checkExits(lit.Body)
	args := g.arguments(sig, c, env)
	for binding, value := range env {
		args[binding] = value
	}
	g.block(lit.Body, args)
}

func (g *goScan) arguments(sig *types.Signature, c *ast.CallExpr, env goStrings) goStrings {
	args := goStrings{}
	for i, x := range c.Args {
		if i >= sig.Params().Len() {
			break
		}
		arg := sig.Params().At(i)
		g.receivers[arg] = g.receiver(x)
		if v, ok := g.literal(x, env); ok && !g.plan.Writes[arg] {
			args[arg] = v
		}
	}
	return args
}

func (g *goScan) expand(r *ast.RangeStmt, env goStrings) bool {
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
	if !ok || g.info.Defs[id] == nil || g.plan.Writes[g.info.Defs[id]] {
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
		value, ok := g.literal(x, env)
		if !ok {
			return false
		}
		values = append(values, value)
	}
	for _, v := range values {
		if g.steps > goExpansionLimit {
			break
		}
		env[g.info.Defs[id]] = v
		g.block(r.Body, env)
	}
	return true
}

func (g *goScan) register(c *ast.CallExpr, env goStrings) {
	if len(c.Args) != 2 {
		g.issue(c, "expected a pattern and handler")
		return
	}
	pattern, ok := g.literal(c.Args[0], env)
	if !ok {
		g.issue(c, "dynamic route pattern")
		return
	}
	target := g.handler(c.Args[1])
	if target == "" {
		g.issue(c, "unsupported handler expression")
		return
	}
	p := g.pos.PositionFor(c.Pos(), false)
	parsed := gopattern.Parse(pattern)
	route := Route{Method: parsed.Method, Path: parsed.Path, Target: target, File: p.Filename, Line: p.Line, PathStyle: goSegment}
	if !portable(route) {
		g.issue(c, "unsupported Go method or path")
		return
	}
	mux := g.receiver(ast.Unparen(c.Fun).(*ast.SelectorExpr).X)
	if mux == "" || g.mux != "" && mux != g.mux {
		g.issue(c, "multiple or unresolved router instances")
	} else {
		g.mux = mux
	}
	// In-package routers are assumed to dispatch in registration order.
	// ServeMux favors more specific paths even when registered later.
	if !g.plan.Resolved(c) {
		for _, prev := range g.Routes {
			g.comparisons++
			if g.comparisons > 2_000_000 {
				if g.comparisons == 2_000_001 {
					g.issue(c, "route overlap comparison limit reached")
				}
				break
			}
			earlier := gopattern.Pattern{Method: prev.Method, Path: prev.Path}
			if earlier.MayShadow(parsed) {
				g.issue(c, "overlapping patterns may require more specific routes first")
				break
			}
		}
	}
	g.Routes = append(g.Routes, route)
}

// Never serialize a function body or an arbitrary argument into the report.
func (g *goScan) handler(x ast.Expr) string {
	switch e := ast.Unparen(x).(type) {
	case *ast.Ident:
		if e.Name != "nil" {
			return e.Name
		}
	case *ast.SelectorExpr:
		if name := g.handler(e.X); name != "" {
			return name + "." + e.Sel.Name
		}
	case *ast.FuncLit:
		p := g.pos.PositionFor(e.Pos(), false)
		return fmt.Sprintf("func@%s:%d:%d", p.Filename, p.Line, p.Column)
	case *ast.CallExpr:
		var args []string
		for _, arg := range e.Args {
			name := g.handler(arg)
			if name == "" {
				return ""
			}
			args = append(args, name)
		}
		if name := g.handler(e.Fun); name != "" && !e.Ellipsis.IsValid() {
			return name + "(" + strings.Join(args, ", ") + ")"
		}
	}
	return ""
}
