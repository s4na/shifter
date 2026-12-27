// Package sqlargs verifies which Go path inputs provide specific positional
// SQL arguments. It never selects a connection or executes the statement.
package sqlargs

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/pathinputs"
	"github.com/s4na/shifter/internal/source"
	"github.com/s4na/shifter/internal/sqllinks"
)

type Report struct {
	Plans []Plan `json:"plans"`
}

type Plan struct {
	Read      *Read         `json:"read,omitempty"`
	Binding   flows.Binding `json:"binding"`
	Hook      string        `json:"hook"`
	Call      string        `json:"call"`
	Statement string        `json:"statement"`
	Layer     string        `json:"layer"`
	Name      string        `json:"name"`
	Slots     []Slot        `json:"slots"`
}

type Slot struct {
	Position  int    `json:"position"`
	Parameter int    `json:"parameter,omitempty"`
	Path      string `json:"path,omitempty"`
	Inline    bool   `json:"inline,omitempty"`
	Integer   bool   `json:"integer,omitempty"`
}

// Inspect follows only direct calls. A shared hook alone does not establish
// that a particular path value is an argument of a particular operation.
func Inspect(pkg *source.GoPackage, paths []pathinputs.Input, links sqllinks.Report) Report {
	r := Report{Plans: []Plan{}}
	if len(paths) == 0 || len(links.Links) == 0 {
		return r
	}
	lookup := index(pkg)
	inputs := map[flows.Binding]map[string]pathinputs.Input{}
	for _, input := range paths {
		if inputs[input.Binding] == nil {
			inputs[input.Binding] = map[string]pathinputs.Input{}
		}
		inputs[input.Binding][input.Key] = input
	}
	reads := indexReads(links)
	for _, l := range links.Links {
		if len(l.Calls) != 1 || len(l.Inputs) == 0 {
			continue
		}
		at := l.Calls[0].At
		c := lookup.calls[at]
		if c == nil || c.Ellipsis.IsValid() {
			continue
		}
		p := Plan{Binding: l.Binding, Hook: l.Hook, Call: at, Statement: l.Statement, Layer: l.Layer, Name: l.Name}
		seen := false
		for i, v := range l.Inputs {
			slot := Slot{Position: i + 1, Parameter: v.Parameter}
			if v.Parameter > 0 && v.Parameter <= len(c.Args) {
				x := ast.Unparen(c.Args[v.Parameter-1])
				call, inline := x.(*ast.CallExpr)
				if !inline {
					if id, ok := x.(*ast.Ident); ok {
						o := pkg.Object(id)
						if !lookup.changed[o] {
							call = lookup.assigned[o]
						}
					}
				}
				if call != nil {
					input, ok := inputs[l.Binding][pkg.Pos.PositionFor(call.Pos(), false).String()]
					if ok && input.End == pkg.Pos.PositionFor(call.End(), false).String() {
						slot.Path = input.Key
						slot.Inline = inline
						slot.Integer = input.Integer
						seen = true
					}
				}
			}
			p.Slots = append(p.Slots, slot)
		}
		if seen {
			p.Read = reads.match(p, inputs[l.Binding])
			r.Plans = append(r.Plans, p)
		}
	}
	return r
}

type facts struct {
	calls    map[string]*ast.CallExpr
	assigned map[types.Object]*ast.CallExpr
	changed  map[types.Object]bool
}

// Object identity distinguishes a declaration from a later shadow. Any
// explicit mutation or address-taking prevents tracing the local further.
func index(pkg *source.GoPackage) facts {
	f := facts{map[string]*ast.CallExpr{}, map[types.Object]*ast.CallExpr{}, map[types.Object]bool{}}
	mark := func(x ast.Expr) {
		if o := pkg.Object(x); o != nil {
			f.changed[o] = true
		}
	}
	for _, file := range pkg.Files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.CallExpr:
				at := pkg.Pos.PositionFor(v.Pos(), false).String()
				if _, exists := f.calls[at]; exists {
					f.calls[at] = nil
				} else {
					f.calls[at] = v
				}
			case *ast.AssignStmt:
				for _, x := range v.Lhs {
					mark(x)
				}
				if v.Tok == token.DEFINE && len(v.Rhs) == 1 && len(v.Lhs) > 0 {
					id, ok := ast.Unparen(v.Lhs[0]).(*ast.Ident)
					c, call := ast.Unparen(v.Rhs[0]).(*ast.CallExpr)
					if ok && call && id.Name != "_" && pkg.Info.Defs[id] != nil {
						f.assigned[pkg.Info.Defs[id]] = c
					}
				}
			case *ast.UnaryExpr:
				if v.Op == token.AND {
					mark(v.X)
				}
			case *ast.IncDecStmt:
				mark(v.X)
			case *ast.RangeStmt:
				if v.Tok == token.ASSIGN {
					mark(v.Key)
					mark(v.Value)
				}
			}
			return true
		})
	}
	return f
}
