package jbuilder_test

import (
	"strings"
	"testing"
)

func TestConditionalPartials(t *testing.T) {
	const page = "samples/show.json.jbuilder"
	r := inspect(t, map[string]string{
		"samples/_item.json.jbuilder": `json.title sample.title
json.link detail_path(sample.id) if active?`,
		page: `json.extract! @record, :id
json.partial! "samples/item", sample: @record
unless @empty
  json.total @total
else
  json.total 0
end
if @details && @user.allowed?
  json.note @record.note
end`,
	})
	if len(r.Issues) != 0 || strings.Join(r.Needs[page].Helpers, ",") != "detail_path" {
		t.Fatal(r)
	}
	data := map[string]any{"@record": map[string]any{"id": 3, "title": "test"}, "active?": false, "@empty": true, "@details": false}
	got, err := r.Render(page, data)
	if err != nil || string(got) != `{"id":3,"title":"test","total":0}` {
		t.Fatal(string(got), err)
	}
	data["@details"] = true
	if got, err = r.Render(page, data); err == nil || got != nil {
		t.Fatal("missing predicate", string(got), err)
	}
	data["@user"] = map[string]any{"allowed?": false}
	data["@empty"] = false
	data["@total"] = 42
	got, err = r.Render(page, data)
	if err != nil || string(got) != `{"id":3,"title":"test","total":42}` {
		t.Fatal(string(got), err)
	}
}

func TestMergesRejectCollisionsAndNonObjects(t *testing.T) {
	r := inspect(t, map[string]string{
		"samples/_item.json.jbuilder": `json.id item.id`,
		"samples/_list.json.jbuilder": `json.array! rows do |row|;json.id row.id;end`,
		"samples/a.json.jbuilder":     `json.id @other; json.partial! "samples/item", item: @item`,
		"samples/b.json.jbuilder":     `json.id 1 if active?; json.id 2`,
		"samples/c.json.jbuilder":     `json.id 1; json.partial! "samples/list", rows: @rows`,
		"samples/d.json.jbuilder":     `json.note "one"; if active?;json.partial! "samples/missing", item: @item;end`,
		"samples/e.json.jbuilder":     `json.id 1; json.array! @items do |row|;json.title row.title;end`,
	})
	if len(r.Views) != 2 || len(r.Needs) != 2 || len(r.Issues) != 5 {
		t.Fatal(r)
	}
}
