package app

import (
	"testing"

	"github.com/s4na/shifter/internal/routes"
)

func TestRequireCompleteBindings(t *testing.T) {
	route := routes.Route{Method: "GET", Path: "/things/:key", Target: "things#show", File: "config/routes.rb", Line: 3}
	plan := Plan{Routes: []routes.Route{route}, Report: Report{Endpoints: []Endpoint{{Route: route, Kind: "one", SQL: "SELECT label FROM things WHERE id=?", Status: 200, MissingStatus: 404, Fields: []Field{{Name: "label", Kind: "string"}}, Args: []Param{{Name: "key", Kind: "rails_integer"}}}}}}
	if _, err := Generate("to-go", plan, false); err != nil {
		t.Fatal(err)
	}
	for _, invalidate := range []func(*Endpoint){
		func(e *Endpoint) { e.Route.Target = "other#show" },
		func(e *Endpoint) { e.SQL = "" },
		func(e *Endpoint) { e.Args = []Param{{Name: "unknown", Kind: "string"}} },
		func(e *Endpoint) { e.Fields = append(e.Fields, e.Fields[0]) },
		func(e *Endpoint) { e.ContentType = "invalid\r\nname: value" },
		func(e *Endpoint) { e.Kind = "unknown" },
	} {
		copy := plan.Endpoints[0]
		invalidate(&copy)
		bad := plan
		bad.Endpoints = []Endpoint{copy}
		if _, err := Generate("to-go", bad, true); err == nil {
			t.Fatal("invalid endpoint accepted")
		}
	}
}
