// Package pathinputs finds request path reads in incomplete Go handlers.
// It never treats a value used by a call as a translation of that call.
package pathinputs

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/routes/gohandler"
	"github.com/s4na/shifter/internal/routes/registration"
	"github.com/s4na/shifter/internal/source"
)

type Report struct {
	Inputs []Input `json:"inputs"`
	Issues []Issue `json:"issues"`
}

type Issue struct {
	Binding flows.Binding `json:"binding"`
	At      string        `json:"at"`
	Reason  string        `json:"reason"`
}

type Input struct {
	Binding flows.Binding `json:"binding"`
	Hook    string        `json:"hook"`
	Key     string        `json:"key"`
	End     string        `json:"end"`
	Helper  string        `json:"helper,omitempty"`
	Sources []Source      `json:"sources"`
	Integer bool          `json:"integer"`
	Value   string        `json:"value,omitempty"`
	Error   string        `json:"error,omitempty"`
	Ready   bool          `json:"ready"`
}

// Capture reads from Rails route parameters. Other sources require the
// caller to provide Go's Form.Get or a non-route PathValue explicitly.
type Source struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// Extract fills input metadata and splits checked declarations out of
// compound hooks in plans. Later analyses must use these updated hooks.
func Extract(pkg *gohandler.Package, plans []flows.Flow) Report {
	r := Report{Inputs: []Input{}, Issues: []Issue{}}
	handlers := map[string]gohandler.Handler{}
	pkg.Registrations.Walk(func(site registration.Site) {
		h, _ := pkg.Resolve(site.Handler)
		if h.Body != nil {
			handlers[pkg.Pos.PositionFor(h.Body.Pos(), false).String()] = h
		}
	}, func(ast.Node, string) {})
	for i := range plans {
		f := &plans[i]
		h := handlers[f.Source]
		if h.Body == nil || h.Request == nil {
			continue
		}
		s := scanner{Package: pkg, request: h.Request, report: &r, flow: f}
		s.scan(h.Body)
	}
	return r
}

type scanner struct {
	*gohandler.Package
	request types.Object
	report  *Report
	flow    *flows.Flow
}

func (s scanner) at(p token.Pos) string { return s.Pos.PositionFor(p, false).String() }

func (s scanner) scan(body *ast.BlockStmt) {
	changed := s.modified(body)
	file := s.Pos.File(body.Pos())
	var stack []ast.Node
	ast.Inspect(body, func(node ast.Node) bool {
		if node == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		if c, ok := node.(*ast.CallExpr); ok {
			entry, found := s.expression(c)
			if found {
				for _, h := range s.flow.Hooks {
					if h.Kind == "around" {
						continue
					}
					start, end := source.Point(file, h.Key), source.Point(file, h.End)
					if start.IsValid() && c.Pos() >= start && c.End() <= end {
						s.record(h, c, stack, entry, changed)
						break
					}
				}
				return false
			}
		}
		stack = append(stack, node)
		return true
	})
}

func (s scanner) record(h flows.Hook, c *ast.CallExpr, stack []ast.Node, e Input, changed bool) {
	e.Binding, e.Hook, e.Key, e.End = s.flow.Binding, h.Key, s.at(c.Pos()), s.at(c.End())
	problem := func(reason string) { s.report.Issues = append(s.report.Issues, Issue{e.Binding, e.Key, reason}) }
	if changed {
		problem("request or path values may change")
		return
	}
	if len(e.Sources) == 0 {
		problem("expected a static path name")
		return
	}
	registered := false
	for i, item := range e.Sources {
		if item.Kind != "path" {
			continue
		}
		for _, segment := range strings.Split(e.Binding[1], "/") {
			if segment == ":"+item.Name {
				e.Sources[i].Kind = "capture"
				registered = true
				break
			}
		}
	}
	if !registered {
		problem("no matching named path segment in this route")
		return
	}
	if a, ok := stack[len(stack)-1].(*ast.AssignStmt); ok && len(a.Rhs) == 1 {
		s.assignment(&e, h, a, stack[len(stack)-2])
	}
	s.report.Inputs = append(s.report.Inputs, e)
}

// Only a complete local declaration can replace an entire comparison
// hook. Compound hooks still need an explicit implementation.
func (s scanner) assignment(e *Input, h flows.Hook, a *ast.AssignStmt, parent ast.Node) {
	pair := e.Integer && e.Helper == ""
	if pair && len(a.Lhs) != 2 || !pair && len(a.Lhs) != 1 {
		return
	}
	fresh := a.Tok == token.DEFINE
	for i, v := range a.Lhs {
		id, ok := v.(*ast.Ident)
		if !ok {
			return
		}
		if i == 0 {
			e.Value = id.Name
		} else {
			e.Error = id.Name
		}
		fresh = fresh && (id.Name == "_" || s.Info.Defs[id] != nil)
	}
	if !fresh || s.at(a.Pos()) != h.Key {
		return
	}
	if s.at(a.End()) != h.End {
		if h.Kind == "nil" && (!pair || e.Error == "_") {
			e.Ready = s.separate(a, parent, h)
		}
		return
	}
	e.Ready = (pair && h.Kind == "nil" && h.Result == e.Error) || (!e.Integer && h.Kind == "text" && h.Result == e.Value)
}

func (s scanner) modified(body *ast.BlockStmt) bool {
	if s.Replaced(body, s.request) {
		return true
	}
	changed := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.SelectorExpr:
			if v.Sel.Name == "SetPathValue" && s.Same(v.X, s.request) {
				changed = true
			}
		case *ast.CallExpr:
			// In (*http.Request).SetPathValue(r, key, value), the
			// receiver appears as the first explicit argument.
			sel, ok := ast.Unparen(v.Fun).(*ast.SelectorExpr)
			if ok && sel.Sel.Name == "SetPathValue" && len(v.Args) == 3 && s.Same(v.Args[0], s.request) {
				changed = true
			}
		case *ast.AssignStmt:
			for _, dst := range v.Lhs {
				if star, ok := ast.Unparen(dst).(*ast.StarExpr); ok && s.Same(star.X, s.request) {
					changed = true
				}
			}
		}
		return !changed
	})
	return changed
}
