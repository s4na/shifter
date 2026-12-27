// Package railsparts assembles optional controller libraries from one snapshot.
package railsparts

import (
	"github.com/s4na/shifter/internal/app"
	"github.com/s4na/shifter/internal/callbacks"
	"github.com/s4na/shifter/internal/layers/plan"
	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/railsflows"
	"github.com/s4na/shifter/internal/railsparse"
	"github.com/s4na/shifter/internal/railsresponses"
	"github.com/s4na/shifter/internal/routes"
)

// Handlers never promotes a partial action to a complete endpoint.
func Handlers(root string, application app.Plan, views []string) (map[string]plan.Inspection, error) {
	files, err := railsparse.Controllers(root)
	if err != nil {
		return nil, err
	}
	filters, err := params.InspectRails(files)
	if err != nil {
		return nil, err
	}
	parts := map[string]plan.Inspection{}
	parts["params"] = plan.New(filters, len(filters.Filters), len(filters.Issues), "", func(partial bool) (map[string][]byte, error) {
		return params.Generate(filters, partial)
	})
	if len(application.Issues) == 0 {
		return parts, nil
	}
	replies, err := railsresponses.InspectFiles(files, application.NamedPaths)
	if err != nil {
		return nil, err
	}
	parts["responses"] = plan.New(replies, len(replies.Responses), len(replies.Issues), "", func(partial bool) (map[string][]byte, error) {
		return railsresponses.Generate(replies, partial)
	})
	pending := incomplete(application)
	if len(pending) == 0 {
		return parts, nil
	}
	chains, err := callbacks.Inspect(files, pending)
	if err != nil {
		return nil, err
	}
	ready, err := chains.Program()
	if err != nil {
		return nil, err
	}
	parts["callbacks"] = plan.New(chains, len(ready), len(chains.Issues), "", func(bool) (map[string][]byte, error) { return callbacks.Generate(chains) })
	report, err := railsflows.InspectWithViews(files, pending, replies, filters, views)
	if err != nil {
		return nil, err
	}
	parts["flows"] = plan.New(report, len(report.Flows), len(report.Issues), "", func(bool) (map[string][]byte, error) {
		return railsflows.Generate(report)
	})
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
