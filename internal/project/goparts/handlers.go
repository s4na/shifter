// Package goparts builds the related libraries for a Go HTTP package.
// Discovery shares one source snapshot and never binds partial handlers.
package goparts

import (
	"github.com/s4na/shifter/internal/app"
	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/layers"
	"github.com/s4na/shifter/internal/pathinputs"
	"github.com/s4na/shifter/internal/responses"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/gohandler"
	"github.com/s4na/shifter/internal/sqllinks"
)

// Only generate control flow for unresolved bindings. Never add an
// incomplete handler to the list of application endpoints.
func Handlers(root string, plan app.Plan, sqlRoot string, existing map[string]layers.Inspection) (map[string]layers.Inspection, error) {
	pkg, err := gohandler.Read(root)
	if err != nil {
		return nil, err
	}
	replies := responses.Inspect(pkg)
	parts := map[string]layers.Inspection{}
	parts["responses"] = layers.Inspection{
		Report: replies,
		Count:  len(replies.Responses),
		Issues: len(replies.Issues),
		Generate: func(partial bool) (map[string][]byte, error) {
			return responses.Generate(replies, partial)
		},
	}
	complete := map[flows.Binding]bool{}
	key := func(r routes.Route) flows.Binding { return flows.Binding{r.Method, r.Path, r.Target} }
	for _, e := range plan.Endpoints {
		complete[key(e.Route)] = true
	}
	var pending []routes.Route
	for _, r := range plan.Routes {
		if !complete[key(r)] {
			pending = append(pending, r)
		}
	}
	if len(pending) == 0 {
		return parts, nil
	}
	report := flows.Inspect(pkg, pending, replies)
	parts["flows"] = layers.Inspection{
		Report: report,
		Count:  len(report.Flows),
		Issues: len(report.Issues),
		Generate: func(bool) (map[string][]byte, error) {
			return flows.Generate(report)
		},
	}
	if len(report.Flows) == 0 {
		return parts, nil
	}
	inputs := pathinputs.Inspect(pkg, report.Flows)
	if len(inputs.Inputs) > 0 || len(inputs.Issues) > 0 {
		parts["path_inputs"] = layers.Inspection{
			Report: inputs,
			Count:  len(inputs.Inputs),
			Issues: len(inputs.Issues),
			Generate: func(bool) (map[string][]byte, error) {
				return pathinputs.Generate(inputs)
			},
		}
	}
	if sqlRoot != "" {
		links, err := sqllinks.Inspect(root, sqlRoot, pkg.GoPackage, report.Flows, existing)
		if err != nil {
			return nil, err
		}
		parts["sql_links"] = layers.Inspection{
			Report: links,
			Count:  len(links.Reads),
			Issues: len(links.Issues),
			Generate: func(bool) (map[string][]byte, error) {
				return sqllinks.Generate(links)
			},
		}
	}
	return parts, nil
}
