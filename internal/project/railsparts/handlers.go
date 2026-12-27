// Package railsparts assembles optional controller libraries from one snapshot.
package railsparts

import (
	"github.com/s4na/shifter/internal/app"
	"github.com/s4na/shifter/internal/layers"
	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/railsflows"
	"github.com/s4na/shifter/internal/railsparse"
	"github.com/s4na/shifter/internal/responses"
	"github.com/s4na/shifter/internal/routes"
)

// Handlers never promotes a partial action to a complete endpoint.
func Handlers(root string, plan app.Plan) (map[string]layers.Inspection, error) {
	files, err := railsparse.Controllers(root)
	if err != nil {
		return nil, err
	}
	filters, err := params.InspectRails(files)
	if err != nil {
		return nil, err
	}
	parts := map[string]layers.Inspection{}
	parts["params"] = layers.Inspection{
		Report: filters, Count: len(filters.Filters), Issues: len(filters.Issues),
		Generate: func(partial bool) (map[string][]byte, error) {
			return params.Generate(filters, partial)
		},
	}
	if len(plan.Issues) == 0 {
		return parts, nil
	}
	replies, err := responses.InspectRails(files, plan.NamedPaths)
	if err != nil {
		return nil, err
	}
	parts["responses"] = layers.Inspection{
		Report: replies, Count: len(replies.Responses), Issues: len(replies.Issues),
		Generate: func(partial bool) (map[string][]byte, error) {
			return responses.GenerateGo(replies, partial)
		},
	}
	pending := incomplete(plan)
	if len(pending) == 0 {
		return parts, nil
	}
	report, err := railsflows.Inspect(files, pending, replies, filters)
	if err != nil {
		return nil, err
	}
	parts["flows"] = layers.Inspection{
		Report: report, Count: len(report.Flows), Issues: len(report.Issues),
		Generate: func(bool) (map[string][]byte, error) {
			return railsflows.Generate(report)
		},
	}
	return parts, nil
}

func incomplete(plan app.Plan) []routes.Route {
	complete := map[railsflows.Binding]bool{}
	key := func(r routes.Route) railsflows.Binding { return railsflows.Binding{r.Method, r.Path, r.Target} }
	for _, e := range plan.Endpoints {
		complete[key(e.Route)] = true
	}
	var pending []routes.Route
	for _, r := range plan.Routes {
		if !complete[key(r)] {
			pending = append(pending, r)
		}
	}
	return pending
}
