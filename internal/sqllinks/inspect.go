// Package sqllinks matches calls in reviewed Go handler plans with the
// statements already named by the query and mutation parts.
package sqllinks

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
	"strings"

	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/layers/plan"
	"github.com/s4na/shifter/internal/source"
	"github.com/s4na/shifter/internal/sqllinks/catalog"
)

type Report struct {
	Links  []Link  `json:"links"`
	Reads  []Read  `json:"reads"`
	Issues []Issue `json:"issues"`
}

type Issue struct {
	Hook   string `json:"hook,omitempty"`
	At     string `json:"at,omitempty"`
	Reason string `json:"reason"`
}

type Link struct {
	Binding   flows.Binding `json:"binding"`
	Hook      string        `json:"hook"`
	Calls     []Call        `json:"calls"`
	Layer     string        `json:"layer"`
	Name      string        `json:"name"`
	Statement string        `json:"statement"`
	Inputs    []Input       `json:"inputs"`
}

type Call struct {
	At         string   `json:"at"`
	Definition string   `json:"definition"`
	Results    []string `json:"results,omitempty"`
}

type Input struct {
	Parameter int    `json:"parameter,omitempty"`
	From      string `json:"from"`
	Scope     string `json:"scope"`
}

type Read struct {
	CustomReceiver bool          `json:"custom_receiver"`
	Binding        flows.Binding `json:"binding"`
	Hook           string        `json:"hook"`
	Query          string        `json:"query"`
	Result         string        `json:"result"`
	Error          string        `json:"error"`
	Type           string        `json:"type"`
	Types          []string      `json:"types"`
}

// Inspect reads only two explicit packages and their module declarations.
// It does not run the Go toolchain, import dependencies or execute SQL.
func Inspect(root, sqlRoot string, pkg *source.GoPackage, plans []flows.Flow, parts map[string]plan.Inspection) (Report, error) {
	r := Report{Links: []Link{}, Reads: []Read{}, Issues: []Issue{}}
	c, ok := catalog.New(parts)
	if !ok {
		return r, fmt.Errorf("expected Go query and mutation reports")
	}
	path, ok := importPath(root, sqlRoot)
	if !ok {
		r.Issues = append(r.Issues, Issue{Reason: "expected HTTP and SQL packages in the same Go module"})
		return r, nil
	}
	input, err := source.InspectGo(sqlRoot)
	if err != nil {
		return Report{}, err
	}
	s := scanner{reported: map[Issue]bool{}, GoPackage: pkg, db: storage(input, path, c), fields: fields(pkg), parents: map[ast.Node]ast.Node{}, report: r}
	bodies := s.index()
	for _, f := range plans {
		body := bodies[f.Source]
		if body == nil {
			s.report.Issues = append(s.report.Issues, Issue{At: f.Source, Reason: "handler body not found"})
			continue
		}
		s.trace(f, body)
	}
	return s.report, nil
}

type scanner struct {
	reported map[Issue]bool
	*source.GoPackage
	db      *database
	fields  map[types.Object]ast.Expr
	parents map[ast.Node]ast.Node
	report  Report
}

func (s *scanner) index() map[string]*ast.BlockStmt {
	bodies := map[string]*ast.BlockStmt{}
	for _, file := range s.Files {
		var stack []ast.Node
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			if len(stack) > 0 {
				s.parents[n] = stack[len(stack)-1]
			}
			stack = append(stack, n)
			if b, ok := n.(*ast.BlockStmt); ok {
				bodies[position(s.GoPackage, b.Pos())] = b
			}
			return true
		})
	}
	return bodies
}

// Coordinates originate in the same FileSet. Use the physical column,
// ignoring //line directives, just as the flow scanner does.
func point(file *token.File, at string) token.Pos {
	name, coordinates, ok := strings.Cut(at, ":")
	if !ok || name != file.Name() {
		return token.NoPos
	}
	line, col, ok := strings.Cut(coordinates, ":")
	i, e := strconv.Atoi(line)
	j, f := strconv.Atoi(col)
	if !ok || e != nil || f != nil || i < 1 || i > file.LineCount() || j < 1 {
		return token.NoPos
	}
	return file.LineStart(i) + token.Pos(j-1)
}

type callPath struct {
	flow   flows.Flow
	hook   flows.Hook
	top    *ast.CallExpr
	helper *ast.FuncDecl
}

func (s *scanner) trace(f flows.Flow, body *ast.BlockStmt) {
	file := s.Pos.File(body.Pos())
	var calls []*ast.CallExpr
	visitCalls(body, func(c *ast.CallExpr) { calls = append(calls, c) })
	for _, h := range f.Hooks {
		if h.Kind == "around" {
			continue
		}
		start, end := point(file, h.Key), point(file, h.End)
		if !start.IsValid() || !end.IsValid() {
			s.problem(h.Key, h.Key, "invalid hook span")
			continue
		}
		for _, c := range calls {
			if c.Pos() < start || c.End() > end {
				continue
			}
			p := callPath{flow: f, hook: h, top: c}
			if s.link(p, c) {
				continue
			}
			p.helper = s.Function(c.Fun)
			if p.helper == nil || p.helper.Body == nil {
				continue
			}
			visitCalls(p.helper.Body, func(inner *ast.CallExpr) {
				if !s.link(p, inner) && s.Function(inner.Fun) != nil {
					s.problem(h.Key, h.Key, "deeper helper calls require manual review")
				}
			})
		}
	}
}

func (s *scanner) problem(hook, at, reason string) {
	issue := Issue{hook, at, reason}
	if !s.reported[issue] {
		s.reported[issue] = true
		s.report.Issues = append(s.report.Issues, issue)
	}
}

func (s *scanner) link(p callPath, c *ast.CallExpr) bool {
	db := s.db
	fn, found := db.match(s.GoPackage, s.fields, c)
	if !found {
		return false
	}
	at := position(s.GoPackage, c.Pos())
	if fn == nil || len(db.ops[fn]) == 0 {
		s.problem(p.hook.Key, at, "no unique supported SQL statement in this declaration")
		return true
	}
	var calls []Call
	if p.helper != nil {
		calls = append(calls, s.describe(p.top, s.GoPackage, p.helper))
	}
	calls = append(calls, s.describe(c, db.GoPackage, fn))
	for _, op := range db.ops[fn] {
		entry := Link{Binding: p.flow.Binding, Hook: p.hook.Key, Calls: calls, Layer: op.Layer, Name: op.Name,
			Statement: position(db.GoPackage, op.Call.Pos()), Inputs: s.inputs(p, c, fn, op)}
		s.report.Links = append(s.report.Links, entry)
		if read, ok := s.read(p, c, fn, op); ok {
			s.report.Reads = append(s.report.Reads, read)
		}
	}
	return true
}
