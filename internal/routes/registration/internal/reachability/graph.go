// Package reachability locates Go functions that reach HTTP registrations.
// It works on an already parsed package and never loads external dependencies.
package reachability

import (
	"go/ast"
	"go/token"
	"go/types"
)

// Graph holds a startup schedule and binding queries for one package.
// Treat the result, syntax and type information as read-only. Initializers
// are in evaluation order, roots and candidates in declaration order.
type Graph struct {
	Initializers []*ast.CallExpr
	Roots        []*ast.FuncDecl
	// Exclude indirectly referenced functions. A candidate the walker
	// never reaches may belong to a cycle with no known entry point.
	Candidates  []*ast.FuncDecl
	Diagnostics []Diagnostic
	writes      map[types.Object]bool
	fieldWrites map[string]bool

	info    *types.Info
	helpers map[types.Object]*ast.FuncDecl
}

// Diagnostic identifies a registration that needs manual review.
type Diagnostic struct {
	Node   ast.Node
	Reason string
}

// The reverse call graph and reference lists are only needed while building
// the plan. The walker only needs the resolved helper for a particular call.
type index struct {
	*Graph
	callers      map[types.Object][]*ast.FuncDecl
	funcs, queue []*ast.FuncDecl
	references   []*ast.Ident
	literalCalls map[*ast.CallExpr]bool
	direct       map[ast.Expr]bool
}

// Analyze uses object identity to distinguish same-named methods and
// shadowed bindings. Supply Defs, Uses, Types and InitOrder for these
// files. External dependencies can remain unresolved.
func Analyze(files []*ast.File, info *types.Info) *Graph {
	x := index{
		Graph: &Graph{
			info:        info,
			writes:      map[types.Object]bool{},
			fieldWrites: map[string]bool{},
			helpers:     map[types.Object]*ast.FuncDecl{},
		},
		callers:      map[types.Object][]*ast.FuncDecl{},
		literalCalls: map[*ast.CallExpr]bool{},
		direct:       map[ast.Expr]bool{},
	}
	for _, init := range info.InitOrder {
		x.initializerCalls(init.Rhs)
	}
	for _, file := range files {
		for _, decl := range file.Decls {
			x.inspect(decl)
		}
	}
	x.resolveHelpers()
	x.selectRoots()
	return x.Graph
}

func (x *index) issue(n ast.Node, reason string) {
	x.Diagnostics = append(x.Diagnostics, Diagnostic{n, reason})
}

func (x *index) recordInitializer(call *ast.CallExpr) {
	if lit, ok := ast.Unparen(call.Fun).(*ast.FuncLit); ok {
		// Use the ordinary block walker inside an immediately invoked
		// literal, including its conditional and nested registrations.
		ast.Inspect(lit.Body, func(node ast.Node) bool {
			if c, ok := node.(*ast.CallExpr); ok {
				x.literalCalls[c] = true
				if id := calleeID(c); id != nil {
					x.direct[id] = true
				}
			}
			return true
		})
	} else if id := calleeID(call); id != nil {
		x.direct[id] = true
	}
	x.Initializers = append(x.Initializers, call)
}

func (x *index) inspect(decl ast.Decl) {
	fn, _ := decl.(*ast.FuncDecl)
	if fn != nil {
		x.funcs = append(x.funcs, fn)
	}
	ast.Inspect(decl, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.Ident:
			if _, ok := x.info.Uses[v].(*types.Func); ok && !x.direct[v] {
				x.references = append(x.references, v)
			}
		case *ast.SelectorExpr:
			if (v.Sel.Name == "HandleFunc" || v.Sel.Name == "Handle") && !x.direct[v] {
				x.issue(v, "indirect registration method")
			}
		case *ast.RangeStmt:
			if v.Tok == token.ASSIGN {
				x.markWrite(v.Key)
				x.markWrite(v.Value)
			}
		case *ast.AssignStmt:
			for _, dest := range v.Lhs {
				x.markWrite(dest)
			}
		case *ast.UnaryExpr:
			if v.Op == token.AND {
				x.markWrite(v.X)
			}
		case *ast.CallExpr:
			if IsRegistration(v) {
				x.direct[ast.Unparen(v.Fun)] = true
				if x.literalCalls[v] {
					return true
				}
				if fn == nil {
					x.issue(v, "registration outside a function")
				} else {
					x.queue = append(x.queue, fn)
				}
			} else if obj := x.called(v); obj != nil && fn != nil {
				x.direct[calleeID(v)] = true
				x.callers[obj] = append(x.callers[obj], fn)
			}
		}
		return true
	})
}

// Follow callers backwards from each registration. Enqueue each helper's
// callers once, even when multiple paths or cycles lead to the same function.
func (x *index) resolveHelpers() {
	for len(x.queue) > 0 {
		fn := x.queue[0]
		x.queue = x.queue[1:]
		obj := x.info.Defs[fn.Name]
		if obj == nil {
			x.issue(fn, "unresolved registration function")
			continue
		}
		if x.helpers[obj] == nil {
			x.helpers[obj] = fn
			x.queue = append(x.queue, x.callers[obj]...)
		}
	}
}

func (x *index) selectRoots() {
	// A function used as a value may run only under a condition that is
	// invisible at its declaration. Keep explicit calls, but never promote
	// an indirectly referenced helper to an unconditional entry point.
	indirect := map[*ast.FuncDecl]bool{}
	for _, id := range x.references {
		if fn := x.helpers[x.info.Uses[id].(*types.Func).Origin()]; fn != nil {
			x.issue(id, "indirect reference to registration helper")
			indirect[fn] = true
		}
	}
	initialized := map[*ast.FuncDecl]bool{}
	for _, call := range x.Initializers {
		if fn := x.Helper(call); fn != nil {
			initialized[fn] = true
		}
	}
	for call := range x.literalCalls {
		if fn := x.Helper(call); fn != nil {
			initialized[fn] = true
		}
	}
	for _, fn := range x.funcs {
		obj := x.info.Defs[fn.Name]
		if x.helpers[obj] == nil || indirect[fn] {
			continue
		}
		x.Candidates = append(x.Candidates, fn)
		if !initialized[fn] && len(x.callers[obj]) == 0 {
			x.Roots = append(x.Roots, fn)
		}
	}
}

// Helper returns a local function only when it can reach a registration.
func (p *Graph) Helper(c *ast.CallExpr) *ast.FuncDecl {
	return p.helpers[p.called(c)]
}

// Reaches reports whether a call registers a route or calls a known helper.
func (p *Graph) Reaches(c *ast.CallExpr) bool { return IsRegistration(c) || p.Helper(c) != nil }

// Resolved distinguishes a known receiver method from an external one.
func (p *Graph) Resolved(c *ast.CallExpr) bool { return p.called(c) != nil }

// Visit nested calls in evaluation order. A stored function body and the
// right operand of a short-circuit expression need not execute at startup.
// References left unmarked are diagnosed by the indirect-reference pass.
func (x *index) initializerCalls(expr ast.Expr) {
	var stack []ast.Node
	ast.Inspect(expr, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			// An argument of unsafe.Sizeof, Alignof or Offsetof is not evaluated.
			if id := calleeID(v); id != nil && (id.Name == "Sizeof" || id.Name == "Alignof" || id.Name == "Offsetof") {
				if _, local := x.called(v).(*types.Func); !local {
					return false
				}
			}
		case *ast.BinaryExpr:
			if v.Op == token.LAND || v.Op == token.LOR {
				x.initializerCalls(v.X)
				return false
			}
		case nil:
			last := len(stack) - 1
			if c, ok := stack[last].(*ast.CallExpr); ok {
				x.recordInitializer(c)
			}
			stack = stack[:last]
			return false
		}
		stack = append(stack, n)
		return true
	})
}

// IsRegistration recognizes direct Handle and HandleFunc calls.
func IsRegistration(c *ast.CallExpr) bool {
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

func (p *Graph) called(c *ast.CallExpr) types.Object {
	obj := p.info.Uses[calleeID(c)]
	if f, ok := obj.(*types.Func); ok {
		return f.Origin()
	}
	return obj
}

// With external types unresolved, even a selector through a different
// alias may replace the router. Conservatively invalidate the field name.
func (x *index) markWrite(dest ast.Expr) {
	switch e := ast.Unparen(dest).(type) {
	case *ast.Ident:
		if obj := x.info.Uses[e]; obj != nil {
			x.writes[obj] = true
		}
	case *ast.SelectorExpr:
		x.fieldWrites[e.Sel.Name] = true
	case *ast.StarExpr:
		x.markWrite(e.X)
	}
}

// Written reports whether a binding could change after its definition.
func (p *Graph) Written(obj types.Object) bool { return p.writes[obj] }

// FieldWritten conservatively includes writes through aliases.
func (p *Graph) FieldWritten(name string) bool { return p.fieldWrites[name] }
