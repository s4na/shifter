package goinput

import (
	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/goinput/binding"
	"github.com/s4na/shifter/internal/app/goinput/command"
	"github.com/s4na/shifter/internal/app/goinput/read"
	"github.com/s4na/shifter/internal/app/goinput/reply"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/routes"
)

func readHandlers(root string, registered []routes.Route, selects []queries.Query) (endpoint.Report, error) {
	pkg, err := binding.Load(root)
	if err != nil {
		return endpoint.Report{}, err
	}

	out := endpoint.Report{}
	for _, r := range registered {
		handler, reason := pkg.Lookup(r)
		if reason != "" {
			out.Issues = append(out.Issues, routes.Issue{File: r.File, Line: r.Line, Reason: reason})
			continue
		}

		ep := command.Analyze(pkg, handler)
		if ep == nil {
			ep = reply.Standalone(pkg, handler)
		}
		if ep == nil {
			ep = reply.Calculation(pkg, handler)
		}
		if ep == nil {
			ep = read.Analyze(pkg, handler, selects)
		}
		if ep != nil {
			out.Endpoints = append(out.Endpoints, *ep)
		} else {
			p := pkg.Pos.PositionFor(handler.Body.Pos(), false)
			out.Issues = append(out.Issues, routes.Issue{File: p.Filename, Line: p.Line, Reason: "unsupported Go handler statements, query or response conversion"})
		}
	}
	if pkg.Startup != nil {
		out.Issues = append(out.Issues, *pkg.Startup)
	}
	return out, nil
}
