// Package factory selects one statically bound Go HTTP entry point.
// Startup code outside a selected mux factory is never executed.
package factory

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/token"
	"maps"
	"slices"
	"strings"

	"github.com/s4na/shifter/internal/gorails/startup"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/gopattern"
	"github.com/s4na/shifter/internal/routes/registration"
	"github.com/s4na/shifter/internal/source"
)

type Entry struct {
	Owner, Name string
	Files       map[string]string
	Report      routes.Report
	Setup       startup.Config
	// Preserve physical declaration positions before formatting the compiler input.
	Positions *token.FileSet
	Original  []*ast.File
}

func Inspect(root string) (Entry, error) {
	pos := token.NewFileSet()
	files, err := source.GoFilesWithComments(root, pos)
	if err != nil {
		return Entry{}, err
	}
	e := Entry{Files: map[string]string{}, Positions: pos, Original: files}
	var mainFn, factory *ast.FuncDecl
	var mainSource string
	idx := indexPackage(pos, files)
	e.Setup, err = startup.Prepare(root, files, pos, &idx.info)
	if err != nil {
		return Entry{}, err
	}
	idx.prefix = e.Setup.Prefix
	var expected []*ast.CallExpr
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
			if fn.Name.Name == "main" && fn.Recv == nil {
				mainFn = fn
				mainSource = e.Files[name]
			}
			if fn.Name.Name == "init" && fn.Recv == nil {
				return Entry{}, fmt.Errorf("package initialization is unsupported")
			}
			calls := idx.construction(fn)
			if len(calls) == 0 {
				continue
			}
			if e.Name != "" {
				return Entry{}, fmt.Errorf("expected one parameterless mux factory")
			}
			e.Name = fn.Name.Name
			if fn.Recv != nil {
				if len(fn.Recv.List) != 1 {
					return Entry{}, fmt.Errorf("invalid handler receiver")
				}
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
			factory, expected = fn, calls
		}
	}
	if !directEntry(mainSource, e) || idx.prefix > 0 && mainFn != factory {
		return Entry{}, fmt.Errorf("unverified server handoff or external middleware")
	}
	if multipleDatabases(files, e.Owner) {
		return Entry{}, fmt.Errorf("multiple database fields in handler receiver")
	}
	if factory == nil {
		return Entry{}, fmt.Errorf("expected one factory with unconditional ServeMux registrations and a direct handoff")
	}
	e.Report, err = idx.report(pos, files, mainFn, factory, expected)
	if err != nil {
		return Entry{}, err
	}
	return e, nil
}

// The registration walker starts from the outermost caller. directEntry
// has already verified the handoff, so stop that edge at the factory. Keep
// every other reference visible to catch extra calls and indirect uses.
func (idx *index) report(pos *token.FileSet, files []*ast.File, startup, factory *ast.FuncDecl, expected []*ast.CallExpr) (routes.Report, error) {
	info := idx.info
	var handoff *ast.Ident
	for id, obj := range info.Uses {
		if idx.functions[obj] != factory {
			continue
		}
		if handoff != nil || startup == nil || startup == factory || id.Pos() < startup.Body.Pos() || id.End() > startup.Body.End() {
			return routes.Report{}, fmt.Errorf("unexpected reference to mux factory")
		}
		handoff = id
	}
	if startup != nil && startup != factory {
		if handoff == nil {
			return routes.Report{}, fmt.Errorf("unverified server handoff")
		}
		info.Uses = maps.Clone(info.Uses)
		delete(info.Uses, handoff)
	}

	report := routes.Report{Issues: []routes.Issue{}}
	var mux string
	var patterns []gopattern.Pattern
	var err error
	issue := func(n ast.Node, reason string) {
		if err == nil {
			err = fmt.Errorf("registration at line %d: %s", pos.PositionFor(n.Pos(), false).Line, reason)
		}
	}
	register := func(site registration.Site) {
		if err != nil {
			return
		}
		i := len(report.Routes)
		if i >= len(expected) || site.Node != expected[i] || site.LocalMethod || site.Router == "" || mux != "" && site.Router != mux {
			issue(site.Node, "inconsistent ServeMux registration")
			return
		}
		mux = site.Router
		p := pos.PositionFor(site.Node.Pos(), false)
		pattern := gopattern.Parse(site.Pattern)
		target := registration.Target(pos, site.Handler)
		r := routes.Route{Method: pattern.Method, Path: pattern.Path, Target: target, File: p.Filename, Line: p.Line, PathStyle: routes.GoSegment}
		r.EmptyTail = strings.HasPrefix(r.Path, "/*")
		if !r.Portable() {
			issue(site.Node, "unsupported method, path or handler")
			return
		}
		// Match discovery's budget of two million pairwise comparisons.
		if i >= 2000 || slices.ContainsFunc(patterns, func(prev gopattern.Pattern) bool { return prev.MayShadow(pattern) }) {
			issue(site.Node, "too many or overlapping patterns")
			return
		}
		patterns = append(patterns, pattern)
		report.Routes = append(report.Routes, r)
	}
	registration.Analyze(files, &info).Walk(register, issue)
	if err != nil {
		return routes.Report{}, err
	}
	if len(report.Routes) != len(expected) {
		return routes.Report{}, fmt.Errorf("expected all registrations in one factory")
	}
	return report, nil
}
