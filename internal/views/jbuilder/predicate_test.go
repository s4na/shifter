package jbuilder_test

import "testing"

func TestPredicateEvaluation(t *testing.T) {
	const page = "tiles/show.json.jbuilder"
	report := inspect(t, map[string]string{page: `json.ready !!@value
if local_assigns[:show] || (!hidden? && @value)
  json.label @label
end
json.fallback true unless @value || @extra`})
	if len(report.Issues) > 0 {
		t.Fatal(report.Issues)
	}
	for _, tc := range []struct {
		name  string
		input map[string]any
		want  string
	}{
		{"missing map", map[string]any{"@value": true}, ""},
		{"missing right", map[string]any{"@value": true, "local_assigns": map[string]any{}}, ""},
		{"short circuit", map[string]any{"@value": 0, "local_assigns": map[string]any{"show": ""}, "@label": "ok"}, `{"label":"ok","ready":true}`},
		{"negate", map[string]any{"@value": []any{}, "local_assigns": map[string]any{}, "hidden?": false, "@label": "ok"}, `{"label":"ok","ready":true}`},
		{"nil", map[string]any{"@value": nil, "local_assigns": map[string]any{}, "hidden?": true, "@extra": false}, `{"fallback":true,"ready":false}`},
		{"false", map[string]any{"@value": false, "local_assigns": map[string]any{"show": false}, "hidden?": nil, "@extra": true}, `{"ready":false}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := report.Render(page, tc.input)
			if (err == nil) != (tc.want != "") || string(got) != tc.want {
				t.Fatal(string(got), err)
			}
		})
	}
}

func TestPartialHasItsOwnLocalAssigns(t *testing.T) {
	const name = "tiles/show.json.jbuilder"
	report := inspect(t, map[string]string{
		name: `json.rows @rows, partial: "tiles/row", as: :item`,
		"tiles/_row.json.jbuilder": `json.id item.id if local_assigns[:item]
json.detail item.detail if local_assigns[:detail]`,
	})
	input := map[string]any{"local_assigns": map[string]any{"detail": true}, "@rows": []any{map[string]any{"id": 4, "detail": 42}}}
	got, err := report.Render(name, input)
	if err != nil || string(got) != `{"rows":[{"id":4}]}` {
		t.Fatal(string(got), err)
	}
}

func TestPredicateRejectsComputedReads(t *testing.T) {
	report := inspect(t, map[string]string{
		"a.json.jbuilder": `json.label 1 if !allowed?(@user)`,
		"b.json.jbuilder": `json.label 1 if record[:admin] || public?`,
		"c.json.jbuilder": `json.label 1 if local_assigns[key]`,
		"d.json.jbuilder": `json.label 1 if local_assigns[:item_counter]`,
		"e.json.jbuilder": `json.label 1 if local_assigns[:json]`,
		"f.json.jbuilder": `json.label 1 if (run!; public?)`,
		"g.json.jbuilder": `json.label 1 if local_assigns[:show, :other]`,
		"h.json.jbuilder": `json.label !!@item.try(:ready)`,
		"i.json.jbuilder": `json.array! @items do |local_assigns|;json.ok true if local_assigns[:show];end`,
	})
	if len(report.Issues) != 9 || len(report.Views) != 0 {
		t.Fatal(report)
	}
}
