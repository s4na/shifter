package jbuilder_test

import (
	"errors"
	"testing"

	"github.com/s4na/shifter/internal/views"
)

func TestLocalScopeAndTruthiness(t *testing.T) {
	const view = "one.json.jbuilder"
	r := inspect(t, map[string]string{view: `json.rows @items do |row|
  json.label row.label || "blank"
  json.number row.count && row.count
  json.detail do |json|
    json.(@room, :id)
  end
 end
 json.label row.label`})
	data := map[string]any{"row": map[string]any{"label": "outer"}, "@room": map[string]any{"id": 7}, "@items": []any{
		map[string]any{"label": "", "count": 0}, map[string]any{"label": false, "count": nil},
	}}
	got, err := r.Render(view, data)
	const want = `{"label":"outer","rows":[{"detail":{"id":7},"label":"","number":0},{"detail":{"id":7},"label":"blank","number":null}]}`
	if err != nil || string(got) != want {
		t.Fatal(err, string(got), r.Issues)
	}
}

func TestResolveOnlyChosenCallsAndStopOnError(t *testing.T) {
	const view = "one.json.jbuilder"
	r := inspect(t, map[string]string{view: `json.visible enabled? ? viewer.can_read?(row.id, scope: @group) : false`})
	if got := r.Needs[view].Helpers; len(got) != 1 || got[0] != "can_read?" {
		t.Fatal(got)
	}
	data := map[string]any{"enabled?": false}
	got, err := r.Render(view, data)
	if err != nil || string(got) != `{"visible":false}` {
		t.Fatal(string(got), err)
	}
	data["enabled?"] = true
	data["viewer"] = 17
	data["row"] = map[string]any{"id": 23}
	data["@group"] = "local"
	if got, err := r.Render(view, data); err == nil || got != nil {
		t.Fatal("accepted missing helper")
	}
	denied := errors.New("denied")
	got, err = r.RenderWith(view, data, func(call views.Call) (any, error) {
		if !call.Method || call.Receiver != 17 || call.Name != "can_read?" || len(call.Arguments) != 1 || call.Arguments[0] != 23 || call.Keywords["scope"] != "local" {
			t.Fatal(call)
		}
		return true, denied
	})
	if !errors.Is(err, denied) || got != nil {
		t.Fatal(string(got), err)
	}
}

func TestUncachedArrayAndInlinePartial(t *testing.T) {
	const view = "one.json.jbuilder"
	r := inspect(t, map[string]string{
		view:                       `json.columns @tiles, partial: "rows/item", as: :row`,
		"rows/_item.json.jbuilder": `json.cache! row do; json.(row, :id); end`,
	})
	if !r.Needs[view].Uncached {
		t.Fatal("caller did not inherit cache marker")
	}
	one := map[string]any{"id": 1}
	for _, tc := range []struct {
		v    any
		want string
	}{
		{nil, `{"columns":[]}`},
		{one, `{"columns":{"id":1}}`},
		{[]any{one}, `{"columns":[{"id":1}]}`},
	} {
		got, err := r.Render(view, map[string]any{"@tiles": tc.v})
		if err != nil || string(got) != tc.want {
			t.Fatal(err, string(got), r.Issues)
		}
	}
}
