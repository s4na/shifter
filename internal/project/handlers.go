package project

import (
	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/layers"
	"github.com/s4na/shifter/internal/responses"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/gohandler"
)

// Only generate control flow for unresolved bindings. Never add an
// incomplete handler to the list of application endpoints.
func (p *Project) handlers(root string) error {
	pkg, err := gohandler.Read(root)
	if err != nil {
		return err
	}
	replies := responses.Inspect(pkg)
	p.include("responses", layers.Inspection{
		Report: replies,
		Count:  len(replies.Responses),
		Issues: len(replies.Issues),
		Generate: func(partial bool) (map[string][]byte, error) {
			return responses.Generate(replies, partial)
		},
	})
	complete := map[flows.Binding]bool{}
	key := func(r routes.Route) flows.Binding { return flows.Binding{r.Method, r.Path, r.Target} }
	for _, e := range p.Application.Endpoints {
		complete[key(e.Route)] = true
	}
	var pending []routes.Route
	for _, r := range p.Application.Routes {
		if !complete[key(r)] {
			pending = append(pending, r)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	report := flows.Inspect(pkg, pending, replies)
	p.include("flows", layers.Inspection{
		Report: report,
		Count:  len(report.Flows),
		Issues: len(report.Issues),
		Generate: func(bool) (map[string][]byte, error) {
			return flows.Generate(report)
		},
	})
	return nil
}
