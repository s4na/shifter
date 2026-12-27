package recordwrite_test

import (
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/goserver/recordwrite"
	"github.com/s4na/shifter/internal/params"
)

func TestSharedFilterGetsEndpointNames(t *testing.T) {
	var set recordwrite.Set
	var body strings.Builder
	filter := params.Filter{Name: "input", Mode: "permit", Fields: []params.Field{{Key: "label", Kind: "scalar"}}}
	for i, action := range []string{"create", "update"} {
		set.Handler(&body, endpoint.Spec{Write: &endpoint.Write{Action: action, Filter: &filter}}, i+2)
	}
	if !set.NeedsParams() || filter.Name != "input" {
		t.Fatalf("unexpected filter state: %+v", filter)
	}
	files := map[string][]byte{}
	if err := set.Generate(files); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"endpoint2", "endpoint3"} {
		if !strings.Contains(body.String(), name) || !strings.Contains(string(files["params/params.go"]), name) {
			t.Errorf("missing binding for %s", name)
		}
	}
}

func TestDestroyWithoutBody(t *testing.T) {
	var set recordwrite.Set
	var body strings.Builder
	set.Handler(&body, endpoint.Spec{Write: &endpoint.Write{Action: "destroy"}}, 0)
	files := map[string][]byte{}
	if err := set.Generate(files); err != nil {
		t.Fatal(err)
	}
	if set.NeedsParams() || len(files) != 1 || len(files["writes.go"]) == 0 || strings.Contains(body.String(), "params.") {
		t.Fatal("expected only the mutation runtime")
	}
}
