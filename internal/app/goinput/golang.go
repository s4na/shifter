package goinput

import (
	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/goinput/binding"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/routes"
)

type goUnit struct {
	*binding.Package
	queries []queries.Query
}

func readHandlers(root string, registered []routes.Route, selects []queries.Query) (endpoint.Report, error) {
	pkg, err := binding.Load(root)
	if err != nil {
		return endpoint.Report{}, err
	}
	u := goUnit{pkg, selects}
	out := endpoint.Report{}
	for _, r := range registered {
		handler, reason := pkg.Lookup(r)
		if reason != "" {
			out.Issues = append(out.Issues, routes.Issue{File: r.File, Line: r.Line, Reason: reason})
			continue
		}
		body, w, req := handler.Body.List, handler.Writer, handler.Request
		ep := endpoint.Spec{Route: r, Status: 200}
		if u.execReply(&ep, body, w, req) || u.staticReply(&ep, body, w) || u.readReply(&ep, body, w, req) {
			out.Endpoints = append(out.Endpoints, ep)
		} else {
			p := pkg.Pos.PositionFor(handler.Body.Pos(), false)
			out.Issues = append(out.Issues, routes.Issue{File: p.Filename, Line: p.Line, Reason: "unsupported Go handler statements, query or response conversion"})
		}
	}
	return out, nil
}
