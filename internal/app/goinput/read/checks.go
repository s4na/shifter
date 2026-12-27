package read

import (
	"go/ast"
	"go/types"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/goinput/binding"
	"github.com/s4na/shifter/internal/app/goinput/reply"
)

// Keep error checks in source order, separately from SQL's bind order.
// All remaining statements still have to match the complete read grammar.
func (u *reader) checks(ep *endpoint.Spec, h binding.Handler) []ast.Stmt {
	body := h.Body.List
	u.parsed = map[types.Object]string{}
	seenErrors := map[types.Object]bool{}
	for {
		g := reply.ParseGuard(u.Package, h, body)
		if g == nil {
			break
		}
		if g.Check.Bits != 64 || !g.NewError && !seenErrors[g.Err] {
			return nil
		}
		u.parsed[g.Value] = g.Check.Name
		seenErrors[g.Err] = true
		g.Check.Bits = 0 // SQL checks have always implied 64 bits in existing manifests.
		ep.PathChecks = append(ep.PathChecks, g.Check)
		body = body[2:]
	}
	u.errors = seenErrors
	return body
}
