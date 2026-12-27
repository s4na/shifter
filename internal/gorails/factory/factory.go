// Package factory selects one statically bound Go HTTP entry point.
// Startup code outside a selected mux factory is never executed.
package factory

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/token"
	"slices"
	"strconv"

	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/discovery"
	"github.com/s4na/shifter/internal/routes/gopattern"
	"github.com/s4na/shifter/internal/source"
)

type Entry struct {
	Owner, Name string
	Files       map[string]string
	Report      routes.Report
}

type location struct {
	file       string
	start, end int
}

func (l location) contains(file string, line int) bool {
	return file == l.file && l.start <= line && line <= l.end
}

func Inspect(root string) (Entry, error) {
	pos := token.NewFileSet()
	files, err := source.GoFiles(root, pos)
	if err != nil {
		return Entry{}, err
	}
	report, err := discovery.Go(root)
	if err != nil {
		return Entry{}, err
	}
	e := Entry{Files: map[string]string{}}
	var startup location
	var mainSource string
	var factory location
	var expected []gopattern.Pattern
	for _, file := range files {
		name := pos.PositionFor(file.Pos(), false).Filename
		var buf bytes.Buffer
		if err := format.Node(&buf, pos, file); err != nil {
			return Entry{}, err
		}
		e.Files[name] = buf.String()
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			where := location{name, pos.PositionFor(fn.Pos(), false).Line, pos.PositionFor(fn.End(), false).Line}
			if fn.Name.Name == "main" && fn.Recv == nil {
				startup = where
				mainSource = e.Files[name]
			}
			if fn.Name.Name == "init" && fn.Recv == nil {
				return Entry{}, fmt.Errorf("package initialization is unsupported")
			}
			calls := registrations(fn)
			if len(calls) == 0 {
				continue
			}
			if e.Name != "" || fn.Type.Params.NumFields() != 0 {
				return Entry{}, fmt.Errorf("expected one parameterless mux factory")
			}
			factory = where
			e.Name = fn.Name.Name
			if fn.Recv != nil {
				typ := fn.Recv.List[0].Type
				if ptr, ok := typ.(*ast.StarExpr); ok {
					typ = ptr.X
				}
				id, ok := typ.(*ast.Ident)
				if !ok {
					return Entry{}, fmt.Errorf("unsupported handler receiver")
				}
				e.Owner = id.Name
			}
			if err := construction(files, fn, calls); err != nil {
				return Entry{}, err
			}
			expected, err = check(fn, calls)
			if err != nil {
				return Entry{}, err
			}
		}
	}
	if !directEntry(mainSource, e) {
		return Entry{}, fmt.Errorf("unverified server handoff or external middleware")
	}
	if multipleDatabases(files, e.Owner) {
		return Entry{}, fmt.Errorf("multiple database fields in handler receiver")
	}
	if len(expected) == 0 || len(expected) != len(report.Routes) {
		return Entry{}, fmt.Errorf("expected all registrations in one factory")
	}
	for i, r := range report.Routes {
		if !factory.contains(r.File, r.Line) || r.Method != expected[i].Method || r.Path != expected[i].Path {
			return Entry{}, fmt.Errorf("inconsistent route registration")
		}
	}
	// A caller may choose a trace mode or a listener. Its control flow
	// does not alter the straight-line registrations inside a factory.
	for _, issue := range report.Issues {
		if factory == startup || !startup.contains(issue.File, issue.Line) {
			return Entry{}, fmt.Errorf("unresolved registration at line %d", issue.Line)
		}
	}
	e.Report = routes.Report{Routes: report.Routes, Issues: []routes.Issue{}}
	return e, nil
}

func registrations(fn *ast.FuncDecl) []*ast.CallExpr {
	var calls []*ast.CallExpr
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "HandleFunc" || sel.Sel.Name == "Handle") {
				calls = append(calls, call)
			}
		}
		return true
	})
	return calls
}

func check(fn *ast.FuncDecl, calls []*ast.CallExpr) ([]gopattern.Pattern, error) {
	statements := fn.Body.List
	direct := map[*ast.CallExpr]bool{}
	for _, stmt := range statements {
		if expr, ok := stmt.(*ast.ExprStmt); ok {
			if call, ok := expr.X.(*ast.CallExpr); ok {
				direct[call] = true
			}
		}
	}
	var patterns []gopattern.Pattern
	for _, call := range calls {
		if !direct[call] || len(call.Args) != 2 {
			return nil, fmt.Errorf("expected unconditional route registration")
		}
		text, ok := call.Args[0].(*ast.BasicLit)
		if !ok || text.Kind != token.STRING {
			return nil, fmt.Errorf("expected literal route pattern")
		}
		raw, err := strconv.Unquote(text.Value)
		if err != nil {
			return nil, err
		}
		pattern := gopattern.Parse(raw)
		if pattern.Method == "" || slices.ContainsFunc(patterns, func(prev gopattern.Pattern) bool { return prev.MayShadow(pattern) }) {
			return nil, fmt.Errorf("unsupported or overlapping method and path")
		}
		patterns = append(patterns, pattern)
	}
	if fn.Name.Name != "main" || fn.Recv != nil {
		last, ok := statements[len(statements)-1].(*ast.ReturnStmt)
		if !ok || len(last.Results) != 1 {
			return nil, fmt.Errorf("expected a returned ServeMux")
		}
		result, ok := last.Results[0].(*ast.Ident)
		if !ok {
			return nil, fmt.Errorf("expected direct return of the registered mux")
		}
		for _, call := range calls {
			id, ok := call.Fun.(*ast.SelectorExpr).X.(*ast.Ident)
			if !ok || id.Name != result.Name {
				return nil, fmt.Errorf("mixed mux receivers")
			}
		}
	}
	return patterns, nil
}
