package app

import (
	"testing"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/routes"
)

func TestRequireCompleteBindings(t *testing.T) {
	route := routes.Route{Method: "GET", Path: "/things/:key", Target: "things#show", File: "config/routes.rb", Line: 3}
	plan := Plan{Routes: []routes.Route{route}, Report: endpoint.Report{Endpoints: []endpoint.Spec{{Route: route, Kind: "one", SQL: "SELECT label FROM things WHERE id=?", Status: 200, MissingStatus: 404, Fields: []endpoint.Field{{Name: "label", Kind: "string"}}, Args: []endpoint.Param{{Name: "key", Kind: "rails_integer"}}}}}}
	if _, err := Generate("to-go", plan, false); err != nil {
		t.Fatal(err)
	}
	for _, invalidate := range []func(*endpoint.Spec){
		func(e *endpoint.Spec) { e.Route.Target = "other#show" },
		func(e *endpoint.Spec) { e.SQL = "" },
		func(e *endpoint.Spec) { e.Args = []endpoint.Param{{Name: "unknown", Kind: "string"}} },
		func(e *endpoint.Spec) { e.Fields = append(e.Fields, e.Fields[0]) },
		func(e *endpoint.Spec) { e.ContentType = "invalid\r\nname: value" },
		func(e *endpoint.Spec) { e.Kind = "unknown" },
	} {
		copy := plan.Endpoints[0]
		invalidate(&copy)
		bad := plan
		bad.Endpoints = []endpoint.Spec{copy}
		if _, err := Generate("to-go", bad, true); err == nil {
			t.Fatal("invalid endpoint accepted")
		}
	}
}
