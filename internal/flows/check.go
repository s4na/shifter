package flows

import "go/ast"

// Check marks an exact if !check(w, input) { return }. The original two
// hooks remain available. Only an explicit implementation may join them.
type Check struct {
	Parameter   string `json:"parameter,omitempty"`
	Declaration string `json:"declaration"`
	Finish      string `json:"finish"`
}

func (b *builder) check(stmt *ast.IfStmt, branch Step) {
	if branch.Op != "predicate" || len(branch.Then) != 1 || branch.Then[0].Op != "finish" {
		return
	}
	fn, extra := b.EarlyReturn(b.h, stmt)
	if fn == nil {
		return
	}
	var parameter string
	if extra.IsValid() {
		parameter = b.at(extra)
	}
	for i := range b.flow.Hooks {
		h := &b.flow.Hooks[i]
		if h.Key == branch.Key {
			b.automatic++
			h.Check = &Check{Parameter: parameter, Declaration: b.at(fn.Pos()), Finish: branch.Then[0].Key}
			return
		}
	}
}
