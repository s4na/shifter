package railsparts

import (
	"reflect"
	"testing"

	"github.com/s4na/shifter/internal/app"
	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/routes"
)

func TestIncompleteKeepsOtherBindingsToTheSameAction(t *testing.T) {
	complete := routes.Route{Method: "GET", Path: "/one", Target: "samples#show"}
	other := []routes.Route{
		{Method: "POST", Path: "/one", Target: "samples#show"},
		{Method: "GET", Path: "/two", Target: "samples#show"},
	}
	plan := app.Plan{Routes: append([]routes.Route{complete}, other...)}
	plan.Endpoints = []endpoint.Spec{{Route: complete}}
	if got := incomplete(plan); !reflect.DeepEqual(got, other) {
		t.Fatal(got)
	}
}
