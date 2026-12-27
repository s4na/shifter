package endpoint_test

import (
	"testing"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/routes"
)

func TestWritableColumnsMustBeKnownAndPermitted(t *testing.T) {
	filter := &params.Filter{Mode: "require_permit", Root: "lamp", Fields: []params.Field{{Key: "name", Kind: "scalar"}}}
	e := endpoint.Spec{
		Status: 201, Kind: "write",
		Route:  routes.Route{Method: "POST", Path: "/lamps"},
		Write:  &endpoint.Write{Action: "create", Table: "lamps", Record: true, Filter: filter},
		Fields: []endpoint.Field{{Name: "id", Kind: "integer"}, {Name: "name", Kind: "string"}},
	}
	if err := e.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"id", "missing", ""} {
		filter.Fields[0].Key = key
		if err := e.Validate(); err == nil {
			t.Errorf("accepted %q", key)
		}
	}
}

func TestResponsesKeepSourceSerialization(t *testing.T) {
	for _, c := range []struct {
		goOrigin            bool
		wantBody, wantEmpty string
	}{
		{true, "true\n", "null\n"},
		{false, "true", ""},
	} {
		if got := endpoint.BodyJSON(true, c.goOrigin); got != c.wantBody {
			t.Errorf("body %q", got)
		}
		if got := endpoint.ErrorJSON(404, nil, c.goOrigin); got != c.wantEmpty {
			t.Errorf("missing %q", got)
		}
	}
	if got := (endpoint.Spec{Kind: "text"}).MediaType(); got != "text/plain; charset=utf-8" {
		t.Fatal(got)
	}
}

func TestRailsHealthHasNoFixedBodyOrQuery(t *testing.T) {
	e := endpoint.Spec{
		Kind: endpoint.RailsHealth, Status: 200,
		Route: routes.Route{Method: "GET", Path: "/ready", Target: endpoint.HealthTarget, PathStyle: "rails"},
	}
	if err := e.Validate(); err != nil || e.MediaType() != "" {
		t.Fatal(err, e.MediaType())
	}
	for _, change := range []func(*endpoint.Spec){
		func(e *endpoint.Spec) { e.Route.Method = "POST" },
		func(e *endpoint.Spec) { e.Route.Target = "checks#show" },
		func(e *endpoint.Spec) { e.Route.Path = "/ready/:format" },
		func(e *endpoint.Spec) { e.Route.PathStyle = "go" },
		func(e *endpoint.Spec) { e.Status = 202 },
		func(e *endpoint.Spec) { e.Body = true },
		func(e *endpoint.Spec) { e.SQL = "SELECT 1" },
		func(e *endpoint.Spec) { e.ContentType = "text/html" },
	} {
		bad := e
		change(&bad)
		if bad.Validate() == nil {
			t.Errorf("accepted %#v", bad)
		}
	}
}

func TestPresenceValidationRequiresKnownStringsAndARecordResponse(t *testing.T) {
	filter := &params.Filter{Mode: "require_permit", Root: "lamp", Fields: []params.Field{{Key: "label", Kind: "scalar"}}}
	e := endpoint.Spec{
		Status: 201, Kind: "write", ContentType: "application/json; charset=utf-8",
		Route:  routes.Route{Method: "POST", Path: "/lamps"},
		Write:  &endpoint.Write{Action: "create", Table: "lamps", Record: true, Filter: filter},
		Fields: []endpoint.Field{{Name: "id", Kind: "integer"}, {Name: "label", Kind: "string"}},
	}
	for _, names := range [][]string{{}, {"id"}, {"label", "label"}, {"unknown"}} {
		e.Write.RequiredStrings = names
		if err := e.Validate(); err == nil {
			t.Fatalf("accepted %+v", names)
		}
	}
	e.Write.RequiredStrings = []string{"label"}
	if err := e.Validate(); err != nil {
		t.Fatal(err)
	}
	e.Status = 204
	e.Write.Record = false
	if err := e.Validate(); err == nil {
		t.Fatal("accepted empty success response")
	}
}
