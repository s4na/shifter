package jbuilder_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/s4na/shifter/internal/views"
)

const selectTag = `json.partial! "tiles/#{tile.style}/tag", tile: tile`

func TestSelectPartialRequiresKnownApprovedKey(t *testing.T) {
	const page = "tiles/show.json.jbuilder"
	r := inspect(t, map[string]string{
		page: selectTag,
		"tiles/day/_tag.json.jbuilder": `sample = tile.label
json.theme "#{sample} in daylight"`,
		"tiles/night/_tag.json.jbuilder":      `json.theme dark(tile.rank)`,
		"tiles/deep/night/_tag.json.jbuilder": `json.other 42`,
	})
	if len(r.Issues) != 0 || !slices.Equal(r.Needs[page].Helpers, []string{"dark", "partial!"}) {
		t.Fatal(r)
	}
	tile := map[string]any{"style": "day", "label": "A"}
	inputs := map[string]any{"tile": tile, "sample": "original"}
	var calls int
	approve := func(c views.Call) (any, error) {
		calls++
		if c.Name != "partial!" || c.Arguments[0] != "day" || c.Keywords["view"] != "tiles/day/_tag.json.jbuilder" {
			t.Fatal(c)
		}
		return true, nil
	}
	got, err := r.RenderWith(page, inputs, approve)
	if err != nil || string(got) != `{"theme":"A in daylight"}` || inputs["sample"] != "original" {
		t.Fatal(string(got), err)
	}
	for _, f := range []views.Resolver{nil, func(views.Call) (any, error) { return false, nil }, func(views.Call) (any, error) { return "yes", nil }, func(views.Call) (any, error) { return nil, errors.New("denied") }} {
		if b, err := r.RenderWith(page, inputs, f); b != nil || err == nil {
			t.Fatal(b, err)
		}
	}
	for _, key := range []any{"../day", "deep/night", "unknown", 1, nil, []any{}} {
		tile["style"] = key
		if b, err := r.RenderWith(page, inputs, approve); b != nil || err == nil {
			t.Fatal(key, b, err)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
	tile["style"] = "day"
	tile["label"] = 55
	if b, err := r.RenderWith(page, inputs, approve); b != nil || err == nil {
		t.Fatal(b, err)
	}
}

func TestCheckEveryPartialAndRejectAmbiguity(t *testing.T) {
	const page = "tiles/show.json.jbuilder"
	for _, body := range []string{selectTag, `raise "unsupported"`, `json.partial! "missing/page", tile: tile`, `row = tile
json.id row.id`} {
		r := inspect(t, map[string]string{page: "json.id 1\n" + selectTag,
			"tiles/day/_tag.json.jbuilder":   `json.theme "light"`,
			"tiles/night/_tag.json.jbuilder": body})
		if _, ok := r.Views[page]; ok {
			t.Fatal(body, r)
		}
	}
}

func TestOnlyDataAliasesAndWholeDirectorySegment(t *testing.T) {
	files := map[string]string{
		"tiles/day/_tag.json.jbuilder": `json.theme "light"`,
		"missing.json.jbuilder":        `json.partial! "other/#{tile.style}/tag", tile: tile`,
		"mixed.json.jbuilder":          `json.partial! "tiles/d#{tile.style}/tag", tile: tile`,
		"nested.json.jbuilder":         `json.partial! "tiles/#{tile.style}/#{name}", tile: tile`,
		"code.json.jbuilder":           `json.partial! "tiles/#{send(:style)}/tag", tile: tile`,
		"self.json.jbuilder": `row = row.id
json.id row`,
		"multiple.json.jbuilder": `row = tile.id
row = tile.title
json.id row`,
		"builder.json.jbuilder": `json = tile
json.id 3`,
		"empty.json.jbuilder":  `tile = @tile`,
		"effect.json.jbuilder": `json.theme "#{log!; tile.label} faded"`,
	}
	r := inspect(t, files)
	if len(r.Views) != 1 || len(r.Issues) != len(files)-1 {
		t.Fatal(r)
	}
}
