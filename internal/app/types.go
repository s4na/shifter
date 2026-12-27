// Package app translates HTTP endpoints with statically known behavior.
package app

import (
	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/records"
	"github.com/s4na/shifter/internal/routes"
)

// Inputs holds the reports inspected before matching a handler to a route.
type Inputs struct {
	Params  params.Report  `json:"params"`
	Routes  routes.Report  `json:"routes"`
	Records records.Report `json:"records"`
	Queries queries.Report `json:"queries"`
}
