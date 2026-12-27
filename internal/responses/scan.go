// Package responses extracts individual constant HTTP responses. Choosing
// when to send one, including authorization, remains the caller's job.
package responses

import (
	"fmt"
	"go/ast"

	"github.com/s4na/shifter/internal/routes/gohandler"
	"github.com/s4na/shifter/internal/routes/registration"
)

// Binding identifies a possible caller, never a rule for dispatch.
type Binding struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Pattern string `json:"pattern"`
	Wrapped bool   `json:"wrapped"`
}

type Response struct {
	Key         string    `json:"key"`
	File        string    `json:"file"`
	Line        int       `json:"line"`
	Column      int       `json:"column"`
	Kind        string    `json:"kind"`
	Status      int       `json:"status"`
	Value       string    `json:"value,omitempty"`
	ContentType string    `json:"content_type,omitempty"`
	Bindings    []Binding `json:"bindings"`
}

type Issue struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

type Report struct {
	Responses []Response `json:"responses"`
	Issues    []Issue    `json:"issues"`
}

type scanner struct {
	Report
	*gohandler.Package
	seen map[*ast.BlockStmt][]int
}

// Go inspects one package without loading its dependencies or executing code.
// A single response may be reachable through several registrations.
func Go(root string) (Report, error) {
	pkg, err := gohandler.Read(root)
	if err != nil {
		return Report{}, err
	}
	return Inspect(pkg), nil
}

// Inspect accepts an already parsed package so a project can share one
// snapshot of the source locations with the handler control flow.
func Inspect(pkg *gohandler.Package) Report {
	s := scanner{Package: pkg, Report: Report{Responses: []Response{}, Issues: []Issue{}}, seen: map[*ast.BlockStmt][]int{}}
	s.Registrations.Walk(s.collect, s.issue)
	return s.Report
}

func (s *scanner) issue(n ast.Node, reason string) {
	p := s.Pos.PositionFor(n.Pos(), false)
	s.Issues = append(s.Issues, Issue{p.Filename, p.Line, reason})
}

func (s *scanner) collect(site registration.Site) {
	h, wrapped := s.Resolve(site.Handler)
	if h.Body == nil {
		s.issue(site.Node, "expected a local HTTP handler or one local wrapper")
		return
	}
	indexes, ok := s.seen[h.Body]
	if !ok {
		indexes = s.fragments(h)
		s.seen[h.Body] = indexes
	}
	if len(indexes) == 0 {
		s.issue(site.Node, "no supported terminal response in this handler")
		return
	}
	p := s.Pos.PositionFor(site.Node.Pos(), false)
	for _, i := range indexes {
		r := &s.Responses[i]
		r.Bindings = append(r.Bindings, Binding{p.Filename, p.Line, site.Pattern, wrapped})
	}
}

// A branch can return immediately after a response. Only the outermost
// handler body may end without an explicit return. Nested functions are
// separate control flows and can capture an unrelated writer.
func (s *scanner) fragments(h gohandler.Handler) []int {
	if s.Replaced(h.Body, h.Writer) {
		s.issue(h.Body, "response writer may be replaced")
		return nil
	}
	start := len(s.Responses)
	s.block(h.Body, h, prefix{})
	var indexes []int
	for i := start; i < len(s.Responses); i++ {
		indexes = append(indexes, i)
	}
	return indexes
}

func (s *scanner) block(b *ast.BlockStmt, h gohandler.Handler, p prefix) (prefix, bool) {
	for i, stmt := range b.List {
		switch x := stmt.(type) {
		case *ast.ReturnStmt:
			return p, true
		case *ast.BlockStmt:
			next, returns := s.block(x, h, p)
			if returns {
				return next, true
			}
			p = next
			continue
		case *ast.IfStmt:
			next, returns := s.branch(x, h, p)
			if returns {
				return next, true
			}
			p = next
			continue
		}
		ast.Inspect(stmt, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.BlockStmt:
				s.block(x, h, p)
				return false
			}
			return true
		})
		terminal := b == h.Body
		if i+1 < len(b.List) {
			ret, ok := b.List[i+1].(*ast.ReturnStmt)
			terminal = ok && len(ret.Results) == 0
		}
		if terminal {
			s.record(stmt, h, p)
		}
		s.advance(&p, stmt, h)
	}
	return p, false
}

func (s *scanner) record(stmt ast.Stmt, h gohandler.Handler, pre prefix) {
	r, matched := s.response(stmt, h)
	if !matched {
		return
	}
	if !pre.apply(&r) {
		s.issue(stmt, "earlier response writes or unknown response headers")
		return
	}
	p := s.Pos.PositionFor(stmt.Pos(), false)
	r.File, r.Line, r.Column = p.Filename, p.Line, p.Column
	r.Key = key(r)
	if !valid(r) {
		s.issue(stmt, "unsupported response status, text or redirect destination")
		return
	}
	if pre.manualHeaders {
		s.issue(stmt, "additional headers or cookies must be handled by the caller")
	}
	s.Responses = append(s.Responses, r)
}

func key(r Response) string { return fmt.Sprintf("%s:%d:%d", r.File, r.Line, r.Column) }
