package resolution_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/s4na/shifter/internal/views"
	"github.com/s4na/shifter/internal/views/resolution"
)

// Exercise the portable program directly. No source parser or Ruby install
// is needed to verify partial resolution, rendering and generated data.
func TestResolveRenderAndGenerate(t *testing.T) {
	r := views.Report{Views: map[string]views.Node{
		"main": {Op: "partial", View: "item", Path: []string{"@record"}, Local: "value"},
		"item": {Op: "object", Uncached: true, Fields: map[string]views.Node{
			"link": {Op: "helper", Name: "link", Args: [][]string{{"value", "id"}}},
		}},
		"broken": {Op: "partial", View: "absent"},
		"loop":   {Op: "partial", View: "loop"},
	}}
	resolution.Resolve(&r)
	if !slices.Equal(r.Names(), []string{"item", "main"}) || len(r.Issues) != 2 {
		t.Fatal(r)
	}
	needs := r.Needs["main"]
	if !needs.Uncached || !slices.Equal(needs.Helpers, []string{"link"}) {
		t.Fatal(needs)
	}
	input := map[string]any{"@record": map[string]any{"id": 7}}
	if got, err := r.Render("main", input); err == nil || got != nil {
		t.Fatal(string(got), err)
	}
	got, err := r.RenderWith("main", input, func(c views.Call) (any, error) {
		if c.Name != "link" || !slices.Equal(c.Arguments, []any{7}) {
			return nil, errors.New("unexpected call")
		}
		return "/item/7", nil
	})
	if err != nil || string(got) != `{"link":"/item/7"}` {
		t.Fatal(string(got), err)
	}
	if _, err := r.Generate(false); err == nil {
		t.Fatal("generated without reviewing issues")
	}
	files, err := r.Generate(true)
	if err != nil || len(files["views.json"]) == 0 {
		t.Fatal(err)
	}
}
