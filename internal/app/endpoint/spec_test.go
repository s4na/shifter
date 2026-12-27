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
