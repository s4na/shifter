package routes

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"os"
	"strings"
)

// Go scans one Go package, in the default build context. No module lookup,
// package loading or application execution is needed.
func Go(root string) (Report, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return Report{}, err
	}
	defer dir.Close()
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return Report{}, err
	}
	ctx := build.Default
	ctx.OpenFile = func(path string) (io.ReadCloser, error) { return dir.Open(path) }
	g := goScan{pos: token.NewFileSet()}
	var files []*ast.File
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") ||
			strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") || entry.IsDir() {
			continue
		}
		if !entry.Type().IsRegular() {
			return Report{}, fmt.Errorf("expected a regular Go file: %s", name)
		}
		match, err := ctx.MatchFile(".", name)
		if err != nil {
			return Report{}, err
		}
		if !match {
			continue
		}
		src, err := dir.ReadFile(name)
		if err != nil {
			return Report{}, err
		}
		f, err := parser.ParseFile(g.pos, name, src, parser.SkipObjectResolution)
		if err != nil {
			return Report{}, err
		}
		if len(files) != 0 && files[0].Name.Name != f.Name.Name {
			return Report{}, fmt.Errorf("expected a single Go package")
		}
		files = append(files, f)
	}
	if len(files) == 0 {
		return Report{}, fmt.Errorf("no buildable Go files")
	}
	g.scan(files)
	return g.Report, nil
}

const goExpansionLimit = 100_000

type goScan struct {
	Report
	pos           *token.FileSet
	info          types.Info
	mutable       map[types.Object]bool
	mutableFields map[string]bool
	helpers       map[types.Object]*ast.FuncDecl
	active        map[*ast.FuncDecl]bool
	steps         int
	comparisons   int
	mux           string
	receivers     map[types.Object]string
}

func (g *goScan) issue(n ast.Node, reason string) {
	p := g.pos.PositionFor(n.Pos(), false)
	g.Issues = append(g.Issues, Issue{File: p.Filename, Line: p.Line, Reason: reason})
}

// Follow only local functions that can reach a registration. Use declaration
// identity to distinguish same-named methods and shadowed variables. External
// dependencies deliberately stay unresolved.
func (g *goScan) scan(files []*ast.File) {
	g.info = types.Info{
		Defs:  map[*ast.Ident]types.Object{},
		Uses:  map[*ast.Ident]types.Object{},
		Types: map[ast.Expr]types.TypeAndValue{},
	}
	conf := types.Config{Error: func(error) {}}
	conf.Check("input", g.pos, files, &g.info)
	g.active = map[*ast.FuncDecl]bool{}
	g.receivers = map[types.Object]string{}
	g.mutable = map[types.Object]bool{}
	g.mutableFields = map[string]bool{}
	g.helpers = map[types.Object]*ast.FuncDecl{}
	callers := map[types.Object][]*ast.FuncDecl{}
	var funcs, queue []*ast.FuncDecl
	var references []*ast.Ident
	var initializers []*ast.CallExpr
	literalCalls := map[*ast.CallExpr]bool{}
	direct := map[ast.Expr]bool{}
	// Go orders package variable initializers by dependency. A call in the
	// body of a stored closure is not itself a package initializer.
	for _, init := range g.info.InitOrder {
		g.initializerCalls(init.Rhs, func(call *ast.CallExpr) {
			if lit, ok := ast.Unparen(call.Fun).(*ast.FuncLit); ok {
				// Use the ordinary block walker inside an immediately invoked
				// literal, including its conditional and nested registrations.
				ast.Inspect(lit.Body, func(node ast.Node) bool {
					if c, ok := node.(*ast.CallExpr); ok {
						literalCalls[c] = true
						if id := calleeID(c); id != nil {
							direct[id] = true
						}
					}
					return true
				})
			} else if id := calleeID(call); id != nil {
				direct[id] = true
			}
			initializers = append(initializers, call)
		})
	}
	for _, file := range files {
		for _, decl := range file.Decls {
			fn, _ := decl.(*ast.FuncDecl)
			if fn != nil {
				funcs = append(funcs, fn)
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				switch v := n.(type) {
				case *ast.Ident:
					if _, ok := g.info.Uses[v].(*types.Func); ok && !direct[v] {
						references = append(references, v)
					}
				case *ast.SelectorExpr:
					if (v.Sel.Name == "HandleFunc" || v.Sel.Name == "Handle") && !direct[v] {
						g.issue(v, "indirect registration method")
					}
				case *ast.RangeStmt:
					if v.Tok == token.ASSIGN {
						g.markWrite(v.Key)
						g.markWrite(v.Value)
					}
				case *ast.AssignStmt:
					for _, x := range v.Lhs {
						g.markWrite(x)
					}
				case *ast.UnaryExpr:
					if v.Op == token.AND {
						g.markWrite(v.X)
					}
				case *ast.CallExpr:
					if registration(v) {
						direct[ast.Unparen(v.Fun)] = true
						if literalCalls[v] {
							return true
						}
						if fn == nil {
							g.issue(v, "registration outside a function")
						} else {
							queue = append(queue, fn)
						}
					} else if obj := g.called(v); obj != nil && fn != nil {
						direct[calleeID(v)] = true
						callers[obj] = append(callers[obj], fn)
					}
				}
				return true
			})
		}
	}
	for len(queue) > 0 {
		fn := queue[0]
		queue = queue[1:]
		obj := g.info.Defs[fn.Name]
		if obj == nil {
			g.issue(fn, "unresolved registration function")
			continue
		}
		if g.helpers[obj] == nil {
			g.helpers[obj] = fn
			queue = append(queue, callers[obj]...)
		}
	}
	// A function used as a value may run only under a condition that is
	// invisible at its declaration. Keep explicit calls, but never promote
	// an indirectly referenced helper to an unconditional entry point.
	indirect := map[*ast.FuncDecl]bool{}
	for _, id := range references {
		if fn := g.helpers[g.info.Uses[id].(*types.Func).Origin()]; fn != nil {
			g.issue(id, "indirect reference to registration helper")
			indirect[fn] = true
		}
	}
	// Initializer calls always run, even when another caller only runs
	// conditionally. Bind each call's own arguments and receiver.
	initialized := map[*ast.FuncDecl]bool{}
	for _, call := range initializers {
		if lit, ok := ast.Unparen(call.Fun).(*ast.FuncLit); ok {
			g.invokeLiteral(lit, call, nil)
		} else if fn := g.helpers[g.called(call)]; fn != nil {
			initialized[fn] = true
			g.invoke(fn, call, nil)
		}
	}
	for call := range literalCalls {
		if fn := g.helpers[g.called(call)]; fn != nil {
			initialized[fn] = true
		}
	}
	var roots int
	for _, fn := range funcs {
		obj := g.info.Defs[fn.Name]
		if g.helpers[obj] != nil && !initialized[fn] && len(callers[obj]) == 0 && !indirect[fn] {
			roots++
			if roots == 2 {
				g.issue(fn, "independent registration functions; order between them is unknown")
			}
			g.walk(fn, nil)
		}
	}
	for _, fn := range funcs {
		if g.helpers[g.info.Defs[fn.Name]] != nil {
			if _, seen := g.active[fn]; !seen && !indirect[fn] {
				g.issue(fn, "unresolved registration call chain")
			}
		}
	}
}

// Visit nested calls in evaluation order. A stored function body and the
// right operand of a short-circuit expression need not execute at startup.
// References left unmarked are diagnosed by the indirect-reference pass.
func (g *goScan) initializerCalls(expr ast.Expr, visit func(*ast.CallExpr)) {
	var stack []ast.Node
	ast.Inspect(expr, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			// An argument of unsafe.Sizeof, Alignof or Offsetof is not evaluated.
			if id := calleeID(v); id != nil && (id.Name == "Sizeof" || id.Name == "Alignof" || id.Name == "Offsetof") {
				if _, local := g.called(v).(*types.Func); !local {
					return false
				}
			}
		case *ast.BinaryExpr:
			if v.Op == token.LAND || v.Op == token.LOR {
				g.initializerCalls(v.X, visit)
				return false
			}
		case nil:
			last := len(stack) - 1
			if c, ok := stack[last].(*ast.CallExpr); ok {
				visit(c)
			}
			stack = stack[:last]
			return false
		}
		stack = append(stack, n)
		return true
	})
}

func registration(c *ast.CallExpr) bool {
	s, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	return ok && (s.Sel.Name == "HandleFunc" || s.Sel.Name == "Handle")
}

func calleeID(c *ast.CallExpr) *ast.Ident {
	callee := ast.Unparen(c.Fun)
	switch generic := callee.(type) {
	case *ast.IndexExpr:
		callee = ast.Unparen(generic.X)
	case *ast.IndexListExpr:
		callee = ast.Unparen(generic.X)
	}
	switch f := callee.(type) {
	case *ast.Ident:
		return f
	case *ast.SelectorExpr:
		return f.Sel
	}
	return nil
}

func (g *goScan) called(c *ast.CallExpr) types.Object {
	obj := g.info.Uses[calleeID(c)]
	if f, ok := obj.(*types.Func); ok {
		return f.Origin()
	}
	return obj
}

// With external types unresolved, even a selector through a different
// alias may replace the router. Conservatively invalidate the field name.
func (g *goScan) markWrite(x ast.Expr) {
	switch e := ast.Unparen(x).(type) {
	case *ast.Ident:
		if obj := g.info.Uses[e]; obj != nil {
			g.mutable[obj] = true
		}
	case *ast.SelectorExpr:
		g.mutableFields[e.Sel.Name] = true
	case *ast.StarExpr:
		g.markWrite(e.X)
	}
}

// Match receiver identities across helper calls. Different instances must not
// silently turn into a single route table.
func (g *goScan) receiver(x ast.Expr) string {
	switch e := ast.Unparen(x).(type) {
	case *ast.Ident:
		obj := g.info.Uses[e]
		if g.mutable[obj] {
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
		if g.mutableFields[e.Sel.Name] {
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
		if c, ok := n.(*ast.CallExpr); ok && (registration(c) || g.helpers[g.called(c)] != nil) {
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
			if exit != nil && n.Pos() > exit.End() && (registration(n) || g.helpers[g.called(n)] != nil || immediate && g.canRegister(lit)) {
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
			if fn := g.helpers[g.called(call)]; registration(call) || fn != nil {
				for _, x := range call.Args {
					g.unsupported(x)
				}
				if registration(call) {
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
						if str, ok := g.literal(s.Rhs[i], env); ok && obj != nil && !g.mutable[obj] {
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
		if c, ok := n.(*ast.CallExpr); ok && (registration(c) || g.helpers[g.called(c)] != nil) {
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
		if v, ok := g.literal(x, env); ok && !g.mutable[arg] {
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
	if !ok || g.info.Defs[id] == nil || g.mutable[g.info.Defs[id]] {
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
	method, path := goPattern(pattern)
	route := Route{Method: method, Path: path, Target: target, File: p.Filename, Line: p.Line}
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
	if g.called(c) == nil {
		for _, prev := range g.Routes {
			g.comparisons++
			if g.comparisons > 2_000_000 {
				if g.comparisons == 2_000_001 {
					g.issue(c, "route overlap comparison limit reached")
				}
				break
			}
			if overlapsGoRoute(prev, route) {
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

func goPattern(pattern string) (string, string) {
	i := strings.IndexAny(pattern, " \t")
	if i == -1 {
		return "", ""
	}
	method, path := pattern[:i], strings.TrimLeft(pattern[i:], " \t")
	if path == "/{$}" {
		return method, "/"
	}
	if path == "/" || strings.ContainsAny(path, ":*") {
		return "", ""
	}
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
			key := part[1 : len(part)-1]
			if name, tail := strings.CutSuffix(key, "..."); tail {
				parts[i] = "*" + name
			} else {
				parts[i] = ":" + key
			}
		}
	}
	return method, strings.Join(parts, "/")
}

// Warn when an earlier path could consume a later, more specific path or
// when two patterns conflict under ServeMux's specificity rules.
func overlapsGoRoute(a, b Route) bool {
	if a.Method != b.Method && !(a.Method == "GET" && b.Method == "HEAD") {
		return false
	}
	x, y := a.Path[1:], b.Path[1:]
	first, second := false, a.Method != b.Method
	for {
		u, restX, moreX := strings.Cut(x, "/")
		v, restY, moreY := strings.Cut(y, "/")
		if strings.HasPrefix(u, "*") {
			return true
		}
		if strings.HasPrefix(v, "*") {
			return second
		}
		if (u == "") != (v == "") {
			return false
		}
		left, right := strings.HasPrefix(u, ":"), strings.HasPrefix(v, ":")
		switch {
		case !left && !right && u != v:
			return false
		case left && !right:
			second = true
		case !left && right:
			first = true
		}
		if moreX != moreY {
			return false
		}
		if !moreX {
			return second || !first
		}
		x, y = restX, restY
	}
}
