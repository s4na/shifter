package inspection

import (
	"go/ast"
	"go/token"

	"github.com/s4na/shifter/internal/native"
	"github.com/s4na/shifter/internal/native/inspection/gocheck"
	"github.com/s4na/shifter/internal/routes/discovery"
	"github.com/s4na/shifter/internal/source"
)

func (r *Report) goServer(in native.Input) {
	root := in.Root
	pkg, err := source.InspectGoDeclarations(root)
	if err != nil {
		r.problem("source", "could not parse the Go package")
		return
	}
	r.SourceFiles = len(pkg.Files)
	ordinals := map[*token.File]int{}
	problem := func(at token.Pos, stage, reason string, positions []int) {
		p := pkg.Pos.PositionFor(at, false)
		r.Problems = append(r.Problems, Problem{Stage: stage, File: ordinals[pkg.Pos.File(at)], Line: p.Line, Column: p.Column, Reason: reason, Routes: positions})
	}
	for i, file := range pkg.Files {
		ordinals[pkg.Pos.File(file.Pos())] = i + 1
		for _, d := range file.Decls {
			if f, ok := d.(*ast.FuncDecl); ok && f.Recv == nil && f.Name.Name == "init" {
				problem(f.Pos(), "initialization", "package initialization is unsupported", nil)
			}
		}
	}
	routes, handlers := discovery.GoRegistrations(pkg)
	r.Routes = len(routes.Routes)
	for _, issue := range routes.Issues {
		r.Problems = append(r.Problems, Problem{Stage: "routes", Line: issue.Line, Reason: "unsupported registration"})
	}
	result := gocheck.Inspect(root, pkg, handlers, in.Module, in.AllFunctions)
	r.HelpersChecked = result.Helpers
	r.DependencyIssues = result.Unsafe
	if result.Unsafe > 0 {
		r.problem("dependency", "unverified local dependency or initialization")
	}
	if !result.Factory {
		r.problem("factory", "no verified server entry point")
	} else {
		r.problem("generation", "server code cannot be generated")
	}
	if !result.Indexed {
		r.problem("declaration", "could not index Go declarations")
		r.pendingRoutes()
		return
	}
	r.MethodsChecked = result.Checked
	for _, failure := range result.Failures {
		problem(failure.At, "method", failure.Reason, failure.Routes)
	}
	r.Blocked, r.Pending = result.Blocked, result.Pending
	if len(r.Pending) > 0 {
		r.Unchecked = map[string]int{"actions": len(r.Pending)}
	}
}
