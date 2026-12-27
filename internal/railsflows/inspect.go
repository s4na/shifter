// Package railsflows plans the order of partially translated controller actions.
// Each action has one definition. Route bindings and all hand-written operations
// must be reviewed explicitly before using a plan.
package railsflows

import (
	_ "embed"

	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/railsparse"
	"github.com/s4na/shifter/internal/railsresponses"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/source/ruby"
)

type Binding [3]string

type Report struct {
	Flows  []Flow         `json:"flows"`
	Issues []routes.Issue `json:"issues"`
}

type Flow struct {
	Bindings []Binding `json:"bindings"`
	Source   string    `json:"source"`
	Hooks    []Hook    `json:"hooks"`
	Steps    []Step    `json:"steps"`
	Rescues  []Rescue  `json:"rescues,omitempty"`
}

// Rescue records the declared names for review. No class is loaded or resolved.
type Rescue struct {
	Source   string   `json:"source"`
	Classes  []string `json:"classes"`
	Variable string   `json:"variable,omitempty"`
	Steps    []Step   `json:"steps"`
}

// View is a candidate for JSON requests only. The caller owns negotiation.
type View struct {
	Name     string `json:"name"`
	Status   int    `json:"status"`
	Implicit bool   `json:"implicit,omitempty"`
}

type Hook struct {
	View   *View  `json:"view,omitempty"`
	Key    string `json:"key"`
	End    string `json:"end"`
	Kind   string `json:"kind"`
	Inputs []Use  `json:"inputs,omitempty"`
}

// Use marks a call inside a hook. A filter or path has an input source.
// A read-like method name cannot establish the receiver or SQL.
type Use struct {
	Source string `json:"source"`
	Kind   string `json:"kind"`
	Filter string `json:"filter,omitempty"`
	Path   string `json:"path,omitempty"`
}

type Step struct {
	Op      string            `json:"op"`
	Key     string            `json:"key,omitempty"`
	Reply   string            `json:"reply,omitempty"`
	Segment string            `json:"segment,omitempty"`
	Then    []Step            `json:"then,omitempty"`
	Else    []Step            `json:"else,omitempty"`
	Formats map[string][]Step `json:"formats,omitempty"`
}

//go:embed controllers.rb
var controllers string

//go:embed views.rb
var viewSites string

//go:embed steps.rb
var steps string

//go:embed filters.rb
var filterSites string

//go:embed paths.rb
var pathSites string

//go:embed rescue.rb
var rescueClauses string

func Inspect(files map[string]string, pending []routes.Route, replies railsresponses.Report, filters params.Report) (Report, error) {
	return InspectWithViews(files, pending, replies, filters, nil)
}

func InspectWithViews(files map[string]string, pending []routes.Route, replies railsresponses.Report, filters params.Report, names []string) (Report, error) {
	program := railsparse.WithControllers(filterSites, pathSites, viewSites, rescueClauses, steps, controllers)
	return ruby.Parse[Report]("Rails flow analysis", program, []any{files, pending, replies.Responses, filters.Filters, names})
}
