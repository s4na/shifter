// Package responses extracts individual constant HTTP responses. Choosing
// when to send one, including authorization, remains the caller's job.
package responses

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"

	"github.com/s4na/shifter/internal/routes/registration"
	"github.com/s4na/shifter/internal/source"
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
	pos   *token.FileSet
	info  types.Info
	funcs map[types.Object]*ast.FuncDecl
	seen  map[*ast.BlockStmt][]int
}

// Go inspects one package without loading its dependencies or executing code.
// A single response may be reachable through several registrations.
func Go(root string) (Report, error) {
	s := scanner{Report: Report{Responses: []Response{}, Issues: []Issue{}},
		pos: token.NewFileSet(), funcs: map[types.Object]*ast.FuncDecl{}, seen: map[*ast.BlockStmt][]int{}}
	files, err := source.GoFiles(root, s.pos)
	if err != nil {
		return Report{}, err
	}
	s.info = types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
	cfg := types.Config{Error: func(error) {}}
	cfg.Check("input", s.pos, files, &s.info)
	for _, file := range files {
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && s.info.Defs[fn.Name] != nil {
				s.funcs[s.info.Defs[fn.Name]] = fn
			}
		}
	}
	registration.Analyze(files, &s.info).Walk(s.collect, s.issue)
	return s.Report, nil
}

func (s *scanner) issue(n ast.Node, reason string) {
	p := s.pos.PositionFor(n.Pos(), false)
	s.Issues = append(s.Issues, Issue{p.Filename, p.Line, reason})
}

func (s *scanner) collect(site registration.Site) {
	h, wrapped := s.handler(site.Handler)
	if h.body == nil {
		s.issue(site.Node, "expected a local HTTP handler or one local wrapper")
		return
	}
	indexes, ok := s.seen[h.body]
	if !ok {
		indexes = s.fragments(h)
		s.seen[h.body] = indexes
	}
	if len(indexes) == 0 {
		s.issue(site.Node, "no supported terminal response in this handler")
		return
	}
	p := s.pos.PositionFor(site.Node.Pos(), false)
	for _, i := range indexes {
		r := &s.Responses[i]
		r.Bindings = append(r.Bindings, Binding{p.Filename, p.Line, site.Pattern, wrapped})
	}
}

type handler struct {
	body            *ast.BlockStmt
	writer, request types.Object
}

func (s *scanner) function(x ast.Expr) *ast.FuncDecl {
	switch expr := ast.Unparen(x).(type) {
	case *ast.Ident:
		return s.funcs[s.info.Uses[expr]]
	case *ast.SelectorExpr:
		if _, ok := ast.Unparen(expr.X).(*ast.Ident); ok {
			return s.funcs[s.info.Uses[expr.Sel]]
		}
	}
	return nil
}

func (s *scanner) handler(x ast.Expr) (handler, bool) {
	wrapped := false
	if call, ok := ast.Unparen(x).(*ast.CallExpr); ok {
		wrapped = !s.symbol(call.Fun, "net/http", "HandlerFunc")
		if len(call.Args) != 1 || call.Ellipsis.IsValid() || wrapped && s.function(call.Fun) == nil {
			return handler{}, false
		}
		x = call.Args[0]
	}
	var sig *ast.FuncType
	var h handler
	if lit, ok := ast.Unparen(x).(*ast.FuncLit); ok {
		sig, h.body = lit.Type, lit.Body
	} else if fn := s.function(x); fn != nil {
		sig, h.body = fn.Type, fn.Body
	}
	if sig == nil || sig.Results != nil || sig.TypeParams != nil {
		return handler{}, false
	}
	fields := sig.Params.List
	if len(fields) < 2 || !wrapped && len(fields) != 2 {
		return handler{}, false
	}
	ptr, ok := ast.Unparen(fields[1].Type).(*ast.StarExpr)
	if !ok || !s.symbol(fields[0].Type, "net/http", "ResponseWriter") || !s.symbol(ptr.X, "net/http", "Request") {
		return handler{}, false
	}
	if len(fields[0].Names) != 1 || len(fields[1].Names) != 1 {
		return handler{}, false
	}
	h.writer = s.info.Defs[fields[0].Names[0]]
	h.request = s.info.Defs[fields[1].Names[0]]
	if h.writer == nil {
		return handler{}, false
	}
	return h, wrapped
}

// A branch can return immediately after a response. Only the outermost
// handler body may end without an explicit return. Nested functions are
// separate control flows and can capture an unrelated writer.
func (s *scanner) fragments(h handler) []int {
	if s.replaced(h) {
		s.issue(h.body, "response writer may be replaced")
		return nil
	}
	start := len(s.Responses)
	last, returned := s.block(h.body, h, prefix{})
	if !returned {
		s.exit(last, h.body.Rbrace)
	}
	var indexes []int
	for i := start; i < len(s.Responses); i++ {
		indexes = append(indexes, i)
	}
	return indexes
}

func (s *scanner) block(b *ast.BlockStmt, h handler, p prefix) (prefix, bool) {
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
		terminal := b == h.body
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
		at := s.pos.PositionFor(pos, false)
		s.Issues = append(s.Issues, Issue{at.Filename, at.Line, "untranslated writer effects at handler exit"})
	}
}

func (s *scanner) record(stmt ast.Stmt, h handler, pre prefix) {
	r, matched := s.response(stmt, h)
	if !matched {
		if s.usesWriter(stmt, h) {
			s.issue(stmt, "unsupported terminal use of the response writer")
		}
		return
	}
	if !pre.apply(&r) {
		s.issue(stmt, "earlier response writes or unknown response headers")
		return
	}
	p := s.pos.PositionFor(stmt.Pos(), false)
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
