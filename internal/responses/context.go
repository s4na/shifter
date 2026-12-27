package responses

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

// An assignment can replace the response destination without introducing
// a new identifier. Do not treat later writes as replies to the request.
func (s *scanner) replaced(h handler) bool {
	found := false
	ast.Inspect(h.body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, dest := range x.Lhs {
				if s.same(dest, h.writer) {
					found = true
				}
			}
		case *ast.RangeStmt:
			if x.Tok == token.ASSIGN && (s.same(x.Key, h.writer) || s.same(x.Value, h.writer)) {
				found = true
			}
		case *ast.UnaryExpr:
			if x.Op == token.AND && s.same(x.X, h.writer) {
				found = true
			}
		}
		return !found
	})
	return found
}

// Track direct writes before a terminal call. A branch inherits the
// surrounding status and media type, but its own writes stay local.
type prefix struct {
	manualHeaders bool
	status        int
	contentType   string
	unknown       bool
}

func (p prefix) apply(r *Response) bool {
	if p.unknown || p.status != 0 && r.Kind != "text" {
		return false
	}
	if p.status != 0 {
		r.Status = p.status
	}
	if r.Kind != "error" && r.Kind != "not_found" && r.Status != 204 && r.Status != 304 {
		r.ContentType = p.contentType
	}
	return true
}

func (s *scanner) advance(p *prefix, stmt ast.Stmt, h handler) {
	if known, matched := s.response(stmt, h); matched {
		if known.Kind != "status" || known.Status == 0 || p.status != 0 {
			p.unknown = true
		}
		p.status = known.Status
		return
	}
	if c := callOf(stmt); c != nil && s.header(c, h.writer, p) {
		return
	}
	// A direct call or assignment involving the writer may already have
	// committed a response. Guards and helpers remain the caller's job.
	p.unknown = p.unknown || s.usesWriter(stmt, h)
}

func (s *scanner) usesWriter(node ast.Node, h handler) bool {
	used := false
	ast.Inspect(node, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && s.info.Uses[id] == h.writer {
			used = true
		}
		return !used
	})
	return used
}

// Only paths that reach the following statement contribute to its prefix.
// If they disagree, the response needs a runtime choice by the caller.
func (s *scanner) branch(b *ast.IfStmt, h handler, p prefix) (prefix, bool) {
	if b.Init != nil {
		s.advance(&p, b.Init, h)
	}
	p.unknown = p.unknown || s.usesWriter(b.Cond, h)
	left, stops := s.block(b.Body, h, p)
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

func (s *scanner) header(c *ast.CallExpr, w types.Object, p *prefix) bool {
	if len(c.Args) != 2 {
		return false
	}
	if s.symbol(c.Fun, "net/http", "SetCookie") && s.same(c.Args[0], w) {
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
	if !ok || sel.Sel.Name != "Header" || !s.same(sel.X, w) {
		return false
	}
	k, ok := s.str(c.Args[0])
	switch {
	case !ok:
		p.unknown = true
	case !strings.EqualFold(k, "Content-Type"):
		p.manualHeaders = true
	default:
		p.contentType, _ = s.str(c.Args[1])
		if p.contentType == "" || p.status != 0 {
			p.unknown = true
		}
	}
	return true
}
