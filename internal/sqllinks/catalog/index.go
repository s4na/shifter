// Package catalog resolves the generated names of reviewed SQL operations
// by matching source location, statement, mode and bind count.
package catalog

import (
	"go/ast"
	"go/constant"
	"strings"

	"github.com/s4na/shifter/internal/layers/plan"
	"github.com/s4na/shifter/internal/mutations"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/source"
)

type key struct {
	file string
	line int
	sql  string
}

type statement struct {
	layer, name, mode string
	count             int
}

type Index map[key]statement

// Use names assigned by the existing parts, including disambiguating
// suffixes. Two statements with indistinguishable locations stay unlinked.
func New(parts map[string]plan.Inspection) (Index, bool) {
	q, qok := parts["queries"].Report.(queries.Report)
	m, mok := parts["mutations"].Report.(mutations.Report)
	if !qok || !mok {
		return nil, false
	}
	out := Index{}
	add := func(k key, s statement) {
		if _, exists := out[k]; exists {
			s = statement{}
		}
		out[k] = s
	}
	for _, row := range q.Queries {
		mode := "many"
		if row.Single {
			mode = "one"
		}
		add(key{row.File, row.Line, row.SQL}, statement{"queries", row.Name, mode, len(row.Args)})
	}
	for _, row := range m.Mutations {
		add(key{row.File, row.Line, row.SQL}, statement{"mutations", row.Name, "write", len(row.Args)})
	}
	return out, true
}

type Operation struct {
	Layer, Name, Mode string
	Call              *ast.CallExpr
	Args              []ast.Expr
}

func (c Index) Find(db *source.GoPackage, x *ast.CallExpr) (Operation, bool) {
	sel, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr)
	if !ok || x.Ellipsis.IsValid() {
		return Operation{}, false
	}
	method := sel.Sel.Name
	mode := ""
	switch method {
	case "Query", "QueryContext":
		mode = "many"
	case "QueryRow", "QueryRowContext":
		mode = "one"
	case "Exec", "ExecContext":
		mode = "write"
	default:
		return Operation{}, false
	}
	i := 0
	if strings.HasSuffix(method, "Context") {
		i++
	}
	if len(x.Args) <= i {
		return Operation{}, false
	}
	v := db.Info.Types[x.Args[i]].Value
	if v == nil || v.Kind() != constant.String {
		return Operation{}, false
	}
	p := db.Pos.PositionFor(sel.Pos(), false)
	s := c[key{p.Filename, p.Line, constant.StringVal(v)}]
	if s.mode != mode || s.count != len(x.Args)-i-1 {
		return Operation{}, false
	}
	return Operation{s.layer, s.name, s.mode, x, x.Args[i+1:]}, true
}
