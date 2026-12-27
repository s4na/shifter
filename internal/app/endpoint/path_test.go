package endpoint_test

import (
	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/routes"
	"testing"
)

func TestCheckedBindingsRequireOneFailureForEachNumber(t *testing.T) {
	check := endpoint.PathCheck{Name: "area", Failure: endpoint.ErrorReply{Status: 400}}
	base := endpoint.Spec{
		Kind: "list", Status: 200,
		Route:      routes.Route{Path: "/shelves/:area/:id"},
		SQL:        "SELECT title FROM books WHERE area = ?",
		Fields:     []endpoint.Field{{Name: "title", Kind: "string"}},
		PathChecks: []endpoint.PathCheck{check},
		Args:       []endpoint.Param{{Name: "area", Kind: endpoint.GoInt64}},
	}
	if err := base.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*endpoint.Spec){
		func(e *endpoint.Spec) { e.Kind = "json" },
		func(e *endpoint.Spec) { e.PathChecks = nil },
		func(e *endpoint.Spec) { e.PathChecks = []endpoint.PathCheck{check, check} },
		func(e *endpoint.Spec) {
			e.PathChecks = []endpoint.PathCheck{{Name: "area", Failure: endpoint.ErrorReply{Status: 200}}}
		},
		func(e *endpoint.Spec) { e.Args = []endpoint.Param{{Name: "area", Kind: "string"}} },
		func(e *endpoint.Spec) { e.Args = []endpoint.Param{{Name: "id", Kind: endpoint.GoInt64}} },
		func(e *endpoint.Spec) { e.Route.Path = "/shelves/*area" },
	} {
		e := base
		change(&e)
		if e.Validate() == nil {
			t.Fatal("accepted invalid check", e)
		}
	}
}
