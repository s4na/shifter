package router

import (
	"reflect"
	"testing"

	"github.com/s4na/shifter/internal/routes"
)

func TestGoTableSelectsOnlyNamedInitializer(t *testing.T) {
	dir := saveRouter(t, map[string][]byte{"types.go": []byte(`package api
type row struct { Method, Pattern, Endpoint, Action string }
type rules []row
const base = "/alerts/"
func install() { m.HandleFunc("GET /other", Other) }
func reset(guide rules) { guide[0].Pattern = "/" }`), "api.go": []byte(`package api
import h "net/http"
var unused, guide = rules{{}}, rules{
  {Method: h.MethodPatch, Pattern: base+"~:name(.:format)", Endpoint: "alerts", Action: "mark"},
  row{Method: "HEAD", Pattern: base+"*rest", Endpoint: "headers"},
}`)})
	report, err := Inspect("to-rails", dir, "guide")
	want := routes.Report{Routes: []routes.Route{
		{Method: "PATCH", Path: "/alerts/~:name", Target: "alerts", Action: "mark", File: "api.go", Line: 4, PathStyle: routes.RailsFormat},
		{Method: "HEAD", Path: "/alerts/*rest", Target: "headers", File: "api.go", Line: 5, PathStyle: routes.RailsNoFormat},
	}, Issues: []routes.Issue{}}
	if err != nil || !reflect.DeepEqual(report, want) {
		t.Fatalf("table: %v %+v", err, report)
	}
	ordinary, err := Inspect("to-rails", dir, "")
	if err != nil || len(ordinary.Issues) > 0 || len(ordinary.Routes) != 1 || ordinary.Routes[0].Path != "/other" {
		t.Fatalf("registration scan: %v %+v", err, ordinary)
	}
	for _, direction := range []string{"to-rails", "to-go"} {
		files, err := Generate(direction, report, false)
		if err != nil {
			t.Fatal(err)
		}
		reverse := map[string]string{"to-go": "to-rails", "to-rails": "to-go"}[direction]
		back, err := Inspect(reverse, saveRouter(t, files), "")
		if err != nil || !reflect.DeepEqual(back, want) {
			t.Fatalf("%s: %v %+v", direction, err, back)
		}
	}
}
