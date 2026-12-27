package flows

import (
	"go/ast"
)

type Guard struct {
	Declaration string `json:"declaration"`
	Receiver    string `json:"receiver,omitempty"`
}

func (b *builder) guard(x ast.Expr) *Guard {
	decl, receiver := b.WrapperIdentity(x)
	if !decl.IsValid() {
		return nil
	}
	g := &Guard{Declaration: b.at(decl)}
	if receiver.IsValid() {
		g.Receiver = b.at(receiver)
	}
	return g
}
