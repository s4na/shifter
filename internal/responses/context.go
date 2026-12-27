package responses

import (
	"go/ast"
	"strings"

	"github.com/s4na/shifter/internal/routes/gohandler"
)

// Track direct writes before a terminal call. A branch inherits the
// surrounding status and media type, but its own writes stay local.
type prefix struct {
	manualHeaders bool
	status        int
	contentType   string
	unknown       bool
}

func (p prefix) apply(r *Response) bool {
	if p.unknown || p.status != 0 && r.Kind != "text" && r.Kind != "json_object" {
		return false
	}
	if p.status != 0 {
		r.Status = p.status
	}
	if r.Kind != "error" && r.Kind != "not_found" {
		r.ContentType = p.contentType
	}
	return true
}

func (s *scanner) advance(p *prefix, stmt ast.Stmt, h gohandler.Handler) {
	if known, matched := s.response(stmt, h); matched {
		if known.Kind != "status" || known.Status == 0 || p.status != 0 {
			p.unknown = true
		}
		p.status = known.Status
		return
	}
	if c := callOf(stmt); c != nil && s.header(c, h, p) {
		return
	}
	// A direct call or assignment involving the writer may already have
	// committed a response. Guards and helpers remain the caller's job.
	p.unknown = p.unknown || s.usesWriter(stmt, h)
}

func (s *scanner) usesWriter(node ast.Node, h gohandler.Handler) bool {
	used := false
	ast.Inspect(node, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && s.Info.Uses[id] == h.Writer {
			used = true
		}
		return !used
	})
	return used
}

// Only paths that reach the following statement contribute to its prefix.
// If they disagree, the response needs a runtime choice by the caller.
func (s *scanner) branch(b *ast.IfStmt, h gohandler.Handler, p prefix) (prefix, bool) {
	if b.Init != nil {
		s.advance(&p, b.Init, h)
	}
	before := p
	p.unknown = p.unknown || s.usesWriter(b.Cond, h)
	left, stops := s.block(b.Body, h, p)
	// Keep a diagnostic on the refusal. Only the successful path can
	// reuse the original writer state, including any earlier headers.
	if stops && !before.unknown && p.unknown && s.writesOnlyOnRefusal(h, b) {
		return before, false
	}
	right, ends := p, false
	switch other := b.Else.(type) {
	case *ast.BlockStmt:
		right, ends = s.block(other, h, p)
	case *ast.IfStmt:
		right, ends = s.branch(other, h, p)
	}
	if stops {
		return right, ends
	}
	if ends || left == right {
		return left, false
	}
	return prefix{unknown: true}, false
}

func (s *scanner) header(c *ast.CallExpr, h gohandler.Handler, p *prefix) bool {
	// Computing a header or cookie value can commit the response before
	// the header is set. Let advance mark that use as an unknown write.
	if len(c.Args) != 2 || s.usesWriter(c.Args[1], h) {
		return false
	}
	if s.Symbol(c.Fun, "net/http", "SetCookie") && s.Same(c.Args[0], h.Writer) {
		p.manualHeaders = true
		return true
	}
	set, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if !ok || set.Sel.Name != "Set" {
		return false
	}
	header, ok := ast.Unparen(set.X).(*ast.CallExpr)
	if !ok || len(header.Args) != 0 {
		return false
	}
	sel, ok := ast.Unparen(header.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Header" || !s.Same(sel.X, h.Writer) {
		return false
	}
	k, ok := s.String(c.Args[0])
	switch {
	case !ok:
		p.unknown = true
	case !strings.EqualFold(k, "Content-Type"):
		p.manualHeaders = true
	default:
		p.contentType, _ = s.String(c.Args[1])
		if p.contentType == "" || p.status != 0 {
			p.unknown = true
		}
	}
	return true
}
