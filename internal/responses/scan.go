// Package responses extracts individual HTTP responses and JSON bodies. Choosing
// when to send one, including authorization, remains the caller's job.
package responses

import (
	"fmt"
	"go/ast"
	"go/token"

	"github.com/s4na/shifter/internal/gojson"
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
	Key         string        `json:"key"`
	File        string        `json:"file"`
	Line        int           `json:"line"`
	Column      int           `json:"column"`
	Kind        string        `json:"kind"`
	Status      int           `json:"status"`
	Value       string        `json:"value,omitempty"`
	ContentType string        `json:"content_type,omitempty"`
	Bindings    []Binding     `json:"bindings"`
	JSONObject  gojson.Object `json:"json_object,omitempty"`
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
	last, returned := s.block(h.Body, h, prefix{})
	if !returned {
		s.exit(last, h.Body.Rbrace)
	}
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
			s.exit(p, x.Pos())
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
		case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.LabeledStmt:
			// Do not descend into arbitrary blocks. Loop control, switch tags,
			// communication and jumps can change the writer before a response.
			if s.usesWriter(stmt, h) {
				s.issue(stmt, "unsupported control flow involving the response writer")
				p.unknown = true
			}
			continue
		}
		terminal := b == h.Body
		if i+1 < len(b.List) {
			ret, ok := b.List[i+1].(*ast.ReturnStmt)
			terminal = ok && len(ret.Results) == 0
		}
		if terminal && s.usesWriter(stmt, h) {
			s.record(stmt, h, p)
			return p, true
		}
		s.advance(&p, stmt, h)
	}
	return p, false
}

// A path can write before a final cleanup statement, or return from a
// nested block without a terminal call. Report the unresolved effect once
// at that exit, even if another branch produced a usable fragment.
func (s *scanner) exit(p prefix, pos token.Pos) {
	if p != (prefix{}) {
		at := s.Pos.PositionFor(pos, false)
		s.Issues = append(s.Issues, Issue{at.Filename, at.Line, "untranslated writer effects at handler exit"})
	}
}

func (s *scanner) record(stmt ast.Stmt, h gohandler.Handler, pre prefix) {
	r, matched := s.response(stmt, h)
	if !matched {
		if s.usesWriter(stmt, h) {
			s.issue(stmt, "unsupported terminal use of the response writer")
		}
		return
	}
	if !pre.apply(&r) {
		s.issue(stmt, "earlier response writes or unknown response headers")
		if r.Kind != "json_object" {
			return
		}
		// A caller can still inspect and emit the JSON bytes without
		// assuming the earlier writes succeeded or the status is 200.
		r.Kind, r.Status = "json_body", 0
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
