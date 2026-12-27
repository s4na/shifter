package jbuilder_test

import "testing"

func TestCacheOptionsAndListOrder(t *testing.T) {
	const page = "tiles/index.json.jbuilder"
	r := inspect(t, map[string]string{
		"tiles/_tile.json.jbuilder":    `json.id tile.id`,
		page:                           `json.array! (@front || []) + @rows, partial: "tiles/tile", as: :tile, cached: ->(it) { [it, it.updated_at] }`,
		"tiles/disabled.json.jbuilder": `json.array! @rows, partial: "tiles/tile", as: :tile, cached: false`,
	})
	if len(r.Issues) > 0 || !r.Needs[page].Uncached || r.Needs["tiles/disabled.json.jbuilder"].Uncached {
		t.Fatal(r)
	}
	front := []any{map[string]any{"id": 2}, nil}
	rows := []any{map[string]any{"id": 1}}
	for _, tc := range []struct {
		a, b any
		want string
	}{
		{front[:1], rows, `[{"id":2},{"id":1}]`},
		{false, rows, `[{"id":1}]`},
		{nil, []any{}, `[]`},
		{nil, nil, ""},
		{"a", "b", ""},
		{[]any{}, 1, ""},
	} {
		got, err := r.Render(page, map[string]any{"@front": tc.a, "@rows": tc.b})
		if (err != nil) != (tc.want == "") || string(got) != tc.want {
			t.Fatal(tc, err, string(got))
		}
	}
	if front[1] != nil {
		t.Fatal("mutated caller-owned slice")
	}
	if got, err := r.Render(page, map[string]any{"@rows": rows}); err == nil || got != nil {
		t.Fatal("missing source was treated as nil")
	}
}

func TestCollectionRejectsDynamicCacheAndComputedLists(t *testing.T) {
	const row = `, partial: "tiles/tile", as: :tile`
	files := map[string]string{"tiles/_tile.json.jbuilder": `json.id tile.id`}
	for i, arg := range []string{
		"@rows" + row + ", cached: fetch_key",
		"@rows" + row + ", cached: ->(it) { audit!; it }",
		"@rows" + row + ", cached: ->(it) { [it, @other] }",
		"@rows" + row + ", cached: ->(it) { key_for(it) }",
		"@rows" + row + ", cached: ->(it, extra) { it }",
		"@rows" + row + ", cached: -> { 1 }",
		"(@front || [1]) + @rows" + row,
		"@front + fetch_rows(@data)" + row,
		"@front + @rows + skip(@more)" + row,
	} {
		files[string(rune('a'+i))+".json.jbuilder"] = "json.array! " + arg
	}
	r := inspect(t, files)
	if len(r.Issues) != len(files)-1 || len(r.Views) != 1 {
		t.Fatal(r)
	}
}
