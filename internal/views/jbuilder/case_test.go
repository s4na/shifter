package jbuilder_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/views"
)

func TestCaseTestsOnlyUntilMatch(t *testing.T) {
	const page = "sample.json.jbuilder"
	r := inspect(t, map[string]string{page: `json.color(
  case @row
  when Cool then @cold
  when Warm then "red"
  when Hot then @hot
  end
)
case @row
when Cool then json.flag false
when Warm then json.flag true
else json.alt 3
end`})
	if len(r.Issues) != 0 || !slices.Equal(r.Needs[page].Helpers, []string{"==="}) {
		t.Fatal(r)
	}
	inputs := map[string]any{"@row": nil}
	var order []string
	check := func(c views.Call) (any, error) {
		if c.Name != "===" || c.Method || len(c.Arguments) != 2 || c.Arguments[1] != nil {
			t.Fatal(c)
		}
		which := c.Arguments[0].(string)
		order = append(order, which)
		return which == "Warm", nil
	}
	got, err := r.RenderWith(page, inputs, check)
	if err != nil || string(got) != `{"color":"red","flag":true}` || !slices.Equal(order, []string{"Cool", "Warm", "Cool", "Warm"}) {
		t.Fatal(err, string(got), order)
	}
	got, err = r.RenderWith(page, inputs, func(views.Call) (any, error) { return false, nil })
	if err != nil || string(got) != `{"alt":3,"color":null}` {
		t.Fatal(err, string(got))
	}
	for _, f := range []views.Resolver{nil, func(views.Call) (any, error) { return "true", nil }} {
		if b, err := r.RenderWith(page, inputs, f); err == nil || b != nil {
			t.Fatal(b, err)
		}
	}
}

func TestCaseRejectsUnsupportedBranches(t *testing.T) {
	files := map[string]string{
		"a.json.jbuilder": `case @row; when A,B then json.id 1; end`,
		"b.json.jbuilder": `case @row; when match?(@row) then json.id 1; end`,
		"c.json.jbuilder": `case; when A then json.id 1; end`,
		"d.json.jbuilder": `case @row; when A then json.id 1; end
json.id 2`,
		"e.json.jbuilder": `json.id(case @row; when A then audit!; 3; else 4; end)`,
		"f.json.jbuilder": `case @row; when A then json.partial! "missing/item", row: @row; end`,
	}
	r := inspect(t, files)
	if len(r.Views) != 0 || len(r.Issues) != len(files) {
		t.Fatal(r)
	}
}

func TestLongCaseDoesNotBlockIndependentViews(t *testing.T) {
	var b strings.Builder
	b.WriteString("case @row\n")
	for i := range 105 {
		fmt.Fprintf(&b, "when Type%d then json.number %d\n", i, i)
	}
	b.WriteString("end")
	r := inspect(t, map[string]string{"long.json.jbuilder": b.String(), "small.json.jbuilder": "json.active true"})
	if len(r.Issues) != 1 || r.Issues[0].File != "app/views/long.json.jbuilder" || !slices.Equal(r.Names(), []string{"small.json.jbuilder"}) {
		t.Fatal(r)
	}
	if _, err := r.Generate(true); err != nil {
		t.Fatal(err)
	}
}
