package app

import (
	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/router"
)

// InspectTable establishes routing order only. It does not tell us which auth,
// middleware or calls surround dispatch.
func InspectTable(root, table string) (Plan, error) {
	r, err := router.Inspect("to-rails", root, table)
	if err != nil {
		return Plan{}, err
	}
	plan := Plan{Origin: "go", Routes: r.Routes}
	plan.Endpoints = []endpoint.Spec{}
	plan.Issues = append([]routes.Issue{}, r.Issues...)
	for _, route := range r.Routes {
		plan.Issues = append(plan.Issues, routes.Issue{File: route.File, Line: route.Line, Reason: "route table requires an explicit handler"})
	}
	return plan, nil
}
