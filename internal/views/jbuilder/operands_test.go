package jbuilder_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/s4na/shifter/internal/views"
)

func TestNestedCallsPassTypedDataWithoutExecutingSource(t *testing.T) {
	const view = "one.json.jbuilder"
	r := inspect(t, map[string]string{
		view: `json.rows @rows.first(2), partial: "rows/entry", as: :row`,
		"rows/_entry.json.jbuilder": `json.label format_row([row, *Current.tags], style: :tiny, size: size_for(9007199254740993), extra: [false, nil, "tag"]).text
json.active row > 1
json.tag local_assigns[:category]`,
	})
	want := []string{">", "[]", "first", "format_row", "size_for"}
	if !slices.Equal(r.Needs[view].Helpers, want) {
		t.Fatal(r.Needs, r.Issues)
	}
	inputs := map[string]any{
		"@rows": []any{4}, "Current": map[string]any{"tags": []any{"red", "green"}},
		"local_assigns": map[string]any{"category": "orange"},
	}
	got, err := r.RenderWith(view, inputs, func(c views.Call) (any, error) {
		switch c.Name {
		case "first":
			if c.Method && c.Arguments[0] == json.Number("2") {
				return c.Receiver, nil
			}
		case ">":
			if c.Method && c.Receiver == 4 && c.Arguments[0] == json.Number("1") {
				return true, nil
			}
		case "[]":
			if c.Method && c.Arguments[0] == views.Symbol("category") {
				return c.Receiver.(map[string]any)["category"], nil
			}
		case "size_for":
			if !c.Method && c.Arguments[0] == json.Number("9007199254740993") {
				return 7, nil
			}
		case "format_row":
			if !c.Method && reflect.DeepEqual(c.Arguments, []any{[]any{4, "red", "green"}}) &&
				reflect.DeepEqual(c.Keywords, map[string]any{"style": views.Symbol("tiny"), "size": 7, "extra": []any{false, nil, "tag"}}) {
				return map[string]any{"text": "small"}, nil
			}
		}
		t.Fatal(c)
		return nil, nil
	})
	if err != nil || string(got) != `{"rows":[{"active":true,"label":"small","tag":"orange"}]}` {
		t.Fatal(string(got), err)
	}
}

func TestStopAtInvalidOperand(t *testing.T) {
	const view = "one.json.jbuilder"
	r := inspect(t, map[string]string{
		view:                   `json.label outer([*@values], flag: inner(true))`,
		"block.json.jbuilder":  `json.label outer(inner(2) { change })`,
		"safe.json.jbuilder":   `json.label outer(@row&.key(3))`,
		"assign.json.jbuilder": `json.label outer(@row.key = 3)`,
		"spread.json.jbuilder": `json.label outer(*@values)`,
	})
	if len(r.Views) != 1 || len(r.Issues) != 4 {
		t.Fatal(r)
	}
	refused := errors.New("refused")
	for _, val := range []any{nil, 2, []any{}} {
		called := false
		got, err := r.RenderWith(view, map[string]any{"@values": val}, func(c views.Call) (any, error) {
			if c.Name != "inner" {
				t.Fatal(c)
			}
			called = true
			return nil, refused
		})
		_, list := val.([]any)
		if err == nil || got != nil || list != called || list != errors.Is(err, refused) {
			t.Fatal(got, err, val, called)
		}
	}
}
