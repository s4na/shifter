package inspection

import (
	"go/ast"
	"go/token"

	"github.com/s4na/shifter/internal/gorails/factory"
	"github.com/s4na/shifter/internal/routes/discovery"
	"github.com/s4na/shifter/internal/source"
)

func (r *Report) goServer(root string) {
	pos := token.NewFileSet()
	files, err := source.GoFiles(root, pos)
	if err != nil {
		r.problem("source", "could not parse the Go package")
		return
	}
	r.SourceFiles = len(files)
	for i, file := range files {
		for _, d := range file.Decls {
			if f, ok := d.(*ast.FuncDecl); ok && f.Recv == nil && f.Name.Name == "init" {
				p := pos.PositionFor(f.Pos(), false)
				r.Problems = append(r.Problems, Problem{"initialization", i + 1, p.Line, p.Column, "package initialization is unsupported"})
			}
		}
	}
	routes, err := discovery.Go(root)
	if err != nil {
		r.problem("routes", "could not inspect registrations")
	} else {
		r.Routes = len(routes.Routes)
		for _, issue := range routes.Issues {
			r.Problems = append(r.Problems, Problem{Stage: "routes", Line: issue.Line, Reason: "unsupported registration"})
		}
	}
	if _, err := factory.Inspect(root); err != nil {
		r.problem("factory", "no verified server entry point")
		r.pendingRoutes()
	} else {
		r.problem("generation", "server code cannot be generated")
		r.pendingRoutes()
	}
}
