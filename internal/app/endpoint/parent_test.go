package endpoint_test

import (
	"testing"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/routes"
)

func TestCollectionParentContract(t *testing.T) {
	spec := endpoint.Spec{Route: routes.Route{Method: "GET", Path: "/boxes/:id/items"}, Kind: "list", Status: 200,
		ParentTable: "boxes", SQL: "SELECT [id] FROM [items] WHERE [box_id] = ?",
		Fields: []endpoint.Field{{Name: "id", Kind: "integer"}}, Args: []endpoint.Param{{Name: "id", Kind: "rails_integer"}},
		MissingStatus: 404, Missing: map[string]any{"error": "missing"}}
	if err := spec.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*endpoint.Spec){
		func(e *endpoint.Spec) { e.ParentTable = "boxes] --" },
		func(e *endpoint.Spec) { e.Route.Method = "POST" },
		func(e *endpoint.Spec) { e.MissingStatus = 0 },
		func(e *endpoint.Spec) { e.Missing = nil },
		func(e *endpoint.Spec) { e.Kind = "one" },
		func(e *endpoint.Spec) { e.Args = []endpoint.Param{{Name: "id", Kind: "string"}} },
	} {
		bad := spec
		change(&bad)
		if bad.Validate() == nil {
			t.Fatal(bad)
		}
	}
}
