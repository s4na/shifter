package discovery

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/registration"
	"github.com/s4na/shifter/internal/source"
)

// GoTable inspects the initializer of one explicitly selected package variable.
// A table can take precedence over other route registrations or be used only
// for diagnostics. Never mix its entries with Handle or HandleFunc calls.
func GoTable(root, name string) (routes.Report, error) {
	if !token.IsIdentifier(name) || name == "_" {
		return routes.Report{}, fmt.Errorf("expected a Go package variable name")
	}
	g := goScan{pos: token.NewFileSet(), Report: routes.Report{Routes: []routes.Route{}, Issues: []routes.Issue{}}}
	files, err := source.GoFiles(root, g.pos)
	if err != nil {
		return routes.Report{}, err
	}
	g.checkPackage(files)
	values, table, err := g.tableLiteral(files, name)
	if err != nil {
		return routes.Report{}, err
	}
	typ := g.info.TypeOf(values)
	if typ == nil {
		return routes.Report{}, fmt.Errorf("unknown route table type")
	}
	slice, ok := typ.Underlying().(*types.Slice)
	if !ok || !types.AssignableTo(typ, table.Type()) {
		return routes.Report{}, fmt.Errorf("expected a slice of route structs")
	}
	row, ok := slice.Elem().Underlying().(*types.Struct)
	if !ok {
		return routes.Report{}, fmt.Errorf("expected a slice of route structs")
	}
	for _, item := range values.Elts {
		lit, ok := ast.Unparen(item).(*ast.CompositeLit)
		if !ok || g.info.TypeOf(lit) == nil || !types.Identical(g.info.TypeOf(lit), slice.Elem()) {
			g.issue(item, "expected a keyed route literal")
			continue
		}
		g.tableEntry(lit, row)
	}
	for _, file := range files {
		g.checkTableChanges(file, table)
	}
	return g.Report, nil
}

func (g *goScan) tableLiteral(files []*ast.File, name string) (*ast.CompositeLit, types.Object, error) {
	var values *ast.CompositeLit
	var table types.Object
	for _, file := range files {
		for _, decl := range file.Decls {
			group, ok := decl.(*ast.GenDecl)
			if !ok || group.Tok != token.VAR {
				continue
			}
			for _, spec := range group.Specs {
				decl := spec.(*ast.ValueSpec)
				for i, id := range decl.Names {
					if id.Name != name {
						continue
					}
					if values != nil || len(decl.Values) != len(decl.Names) {
						return nil, nil, fmt.Errorf("expected a unique route table initialized by a literal")
					}
					values, _ = ast.Unparen(decl.Values[i]).(*ast.CompositeLit)
					table = g.info.Defs[id]
					if values == nil || table == nil {
						return nil, nil, fmt.Errorf("expected a literal route table")
					}
				}
			}
		}
	}
	if values == nil {
		return nil, nil, fmt.Errorf("route table variable not found")
	}
	return values, table, nil
}

func tableField(name string) string {
	switch name {
	case "Method", "Action":
		return name
	case "Path", "Pattern":
		return "Path"
	case "Target", "Endpoint":
		return "Target"
	}
	return ""
}

func (g *goScan) tableEntry(lit *ast.CompositeLit, row *types.Struct) {
	fields := map[string]string{}
	for _, entry := range lit.Elts {
		pair, ok := entry.(*ast.KeyValueExpr)
		if !ok {
			g.issue(lit, "expected named route fields")
			return
		}
		id, ok := pair.Key.(*ast.Ident)
		if !ok {
			g.issue(lit, "invalid route field")
			return
		}
		key := tableField(id.Name)
		obj, index, _ := types.LookupFieldOrMethod(row, false, nil, id.Name)
		field, ok := obj.(*types.Var)
		if key == "" || fields[key] != "" || !ok || len(index) != 1 || !types.Identical(field.Type().Underlying(), types.Typ[types.String]) {
			g.issue(lit, "unknown or ambiguous route field")
			return
		}
		v, ok := registration.Constant(&g.info, pair.Value)
		if !ok || !routes.ValidText(v) {
			g.issue(lit, "expected nonempty constant route fields")
			return
		}
		fields[key] = v
	}
	p := g.pos.PositionFor(lit.Pos(), false)
	path, format := strings.CutSuffix(fields["Path"], "(.:format)")
	style := routes.RailsNoFormat
	if format {
		style = routes.RailsFormat
	}
	r := routes.Route{Method: fields["Method"], Path: path, Target: fields["Target"], Action: fields["Action"], File: p.Filename, Line: p.Line, PathStyle: style}
	if !r.Portable() {
		g.issue(lit, "unsupported table method, path or target")
		return
	}
	g.Routes = append(g.Routes, r)
}

// An initializer cannot represent later direct writes. Keep the static rows
// for inspection but require an explicit partial conversion in this case.
// Derived fields used by compiled matchers are outside the table projection.
func (g *goScan) checkTableChanges(file *ast.File, table types.Object) {
	check := func(x ast.Expr) {
		if sel, ok := ast.Unparen(x).(*ast.SelectorExpr); ok {
			if tableField(sel.Sel.Name) == "" {
				return
			}
			x = sel.X
		}
		if index, ok := ast.Unparen(x).(*ast.IndexExpr); ok {
			x = index.X
		}
		for {
			slice, ok := ast.Unparen(x).(*ast.SliceExpr)
			if !ok {
				break
			}
			x = slice.X
		}
		if id, ok := ast.Unparen(x).(*ast.Ident); ok && g.info.Uses[id] == table {
			g.issue(x, "assignment can change the route table after initialization")
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, dest := range x.Lhs {
				check(dest)
			}
		case *ast.RangeStmt:
			if x.Tok == token.ASSIGN {
				check(x.Key)
				check(x.Value)
			}
		case *ast.CallExpr:
			id, ok := ast.Unparen(x.Fun).(*ast.Ident)
			if !ok || len(x.Args) == 0 || g.info.Uses[id] != types.Universe.Lookup(id.Name) {
				break
			}
			switch id.Name {
			case "clear", "copy":
				check(x.Args[0])
			case "append":
				// Appending to a shortened slice can overwrite older rows.
				if _, sliced := ast.Unparen(x.Args[0]).(*ast.SliceExpr); sliced {
					check(x.Args[0])
				}
			}
		}
		return true
	})
}
