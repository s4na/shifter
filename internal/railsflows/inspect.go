// Package railsflows plans the order of partially translated controller actions.
// Each action has one definition. Route bindings and all hand-written operations
// must be reviewed explicitly before using a plan.
package railsflows

import (
	_ "embed"

	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/railsflows/program"
	"github.com/s4na/shifter/internal/railsparse"
	"github.com/s4na/shifter/internal/railsresponses"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/source/ruby"
)

//go:embed controllers.rb
var controllers string

//go:embed views.rb
var viewSites string

//go:embed bodies.rb
var bodySites string

//go:embed tail.rb
var tail string

//go:embed steps.rb
var steps string

//go:embed filters.rb
var filterSites string

//go:embed paths.rb
var pathSites string

//go:embed rescue.rb
var rescueClauses string

func Inspect(files map[string]string, pending []routes.Route, replies railsresponses.Report, filters params.Report) (program.Report, error) {
	return InspectWithViews(files, pending, replies, filters, nil)
}

func InspectWithViews(files map[string]string, pending []routes.Route, replies railsresponses.Report, filters params.Report, names []string) (program.Report, error) {
	reader := railsparse.WithControllers(filterSites, pathSites, viewSites, bodySites, rescueClauses, tail, steps, controllers)
	return ruby.Parse[program.Report]("Rails flow analysis", reader, []any{files, pending, replies.Responses, filters.Filters, names})
}
