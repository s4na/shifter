package catalog

import (
	"github.com/s4na/shifter/internal/associations"
	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/records"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/views"
)

// Input holds the reports inspected before matching a handler to a route.
type Input struct {
	Rack         map[string]routes.RackReply `json:"rack,omitempty"`
	Associations []associations.Association  `json:"associations,omitempty"`
	Templates    *views.Report               `json:"templates,omitempty"`
	Params       params.Report               `json:"params"`
	Routes       routes.Report               `json:"routes"`
	Records      records.Report              `json:"records"`
	Queries      queries.Report              `json:"queries"`
}
