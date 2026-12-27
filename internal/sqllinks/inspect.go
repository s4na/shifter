// Package sqllinks matches calls in reviewed Go handler plans with the
// statements already named by the query and mutation parts.
package sqllinks

import (
	"fmt"
	"go/ast"
	"go/types"

	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/layers/plan"
	"github.com/s4na/shifter/internal/pathinputs"
	"github.com/s4na/shifter/internal/source"
	"github.com/s4na/shifter/internal/sqllinks/catalog"
	"github.com/s4na/shifter/internal/sqllinks/row"
)

type Report struct {
	Records []Read  `json:"records,omitempty"`
	Links   []Link  `json:"links"`
	Reads   []Read  `json:"reads"`
	Issues  []Issue `json:"issues"`
}

type Issue struct {
	Hook   string `json:"hook,omitempty"`
	At     string `json:"at,omitempty"`
	Reason string `json:"reason"`
}

type Link struct {
	Row       *row.Result   `json:"row,omitempty"`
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
	Columns        []row.Destination `json:"columns,omitempty"`
	CustomReceiver bool              `json:"custom_receiver"`
	Binding        flows.Binding     `json:"binding"`
	Hook           string            `json:"hook"`
	Query          string            `json:"query"`
	Result         string            `json:"result"`
	Error          string            `json:"error"`
	Type           string            `json:"type"`
	Types          []string          `json:"types"`
}

// Inspect reads only two explicit packages and their module declarations.
// It does not run the Go toolchain, import dependencies or execute SQL.
func Inspect(root, sqlRoot string, pkg *source.GoPackage, plans []flows.Flow, parts map[string]plan.Inspection, paths ...pathinputs.Input) (Report, error) {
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
	s := scanner{paths: paths, reported: map[Issue]bool{}, GoPackage: pkg, db: storage(input, path, c), fields: fields(pkg), parents: map[ast.Node]ast.Node{}, report: r}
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
	paths    []pathinputs.Input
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

type callPath struct {
	body   *ast.BlockStmt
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
		start, end := source.Point(file, h.Key), source.Point(file, h.End)
		if !start.IsValid() || !end.IsValid() {
			s.problem(h.Key, h.Key, "invalid hook span")
			continue
		}
		for _, c := range calls {
			if c.Pos() < start || c.End() > end {
				continue
			}
			p := callPath{body: body, flow: f, hook: h, top: c}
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
		if p.helper == nil && fn.Recv != nil && op.Mode == "one" && len(db.ops[fn]) == 1 {
			if custom, known := db.receiver(fn, op.Call); known {
				layout := row.Inspect(db.GoPackage, fn, op.Call)
				if layout != nil {
					layout.CustomReceiver = custom
					assignment, _ := s.parents[c].(*ast.AssignStmt)
					entry.Row = row.References(s.GoPackage, p.body, assignment, p.flow.Hooks, layout)
				}
			}
		}
		s.report.Links = append(s.report.Links, entry)
		if read, ok := s.read(p, c, fn, op, entry.Row); ok {
			if len(read.Columns) != 0 {
				s.report.Records = append(s.report.Records, read)
			} else {
				s.report.Reads = append(s.report.Reads, read)
			}
		}
	}
	return true
}
