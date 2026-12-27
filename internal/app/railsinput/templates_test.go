package railsinput

import (
	"reflect"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/routes"
)

func TestViewProjectionKeepsColumnsSeparateFromWireKeys(t *testing.T) {
	const render = "render formats: [:json], layout: false"
	const list = "@items = Item.order(:id); " + render
	const block = "json.array! @items do |item|; json.title item.label; json.extract! item, :id; end"
	files := map[string]string{
		"app/models/item.rb": "class Item < ActiveRecord::Base; end",
		"db/schema.rb": `ActiveRecord::Schema.define do
  create_table "items" do |t|
    t.string "label"
    t.string "hidden"
    t.string "class"
  end
end`,
		"app/views/items/_row.json.jbuilder":    "json.title entry.label",
		"app/views/items/_row.en.json.jbuilder": "json.leak entry.hidden",
	}
	actions := map[string][2]string{
		"index":       {list, block},
		"one":         {"@item = Item.first; if @item; " + render + "; else; render json: {}, status: 404; end", "json.title @item.label"},
		"unguarded":   {"@item = Item.first; " + render, "json.title @item.label"},
		"shadow":      {list, "json.array! @items do |item|; json.title item.class; end"},
		"local":       {"items = Item.all; " + render, block},
		"wrong":       {list, strings.Replace(block, "@items", "@other", 1)},
		"variable":    {list, strings.Replace(block, "item.label", "other.label", 1)},
		"helper":      {list, strings.Replace(block, "item.label", "format(item.label)", 1)},
		"computed":    {list, strings.Replace(block, "item.label", "item.label.upcase", 1)},
		"cached":      {list, "json.cache! @items do; " + block + "; end"},
		"absent":      {list, ""},
		"cardinality": {"@items = Item.first; " + render, block},
		"layout":      {strings.Replace(list, "false", "true", 1), block},
		"variant":     {list, block},
		"ambiguous":   {list, `json.array! @items, partial: "items/row", as: :entry`},
	}
	for _, key := range []string{"output_buffer", "lookup_context", "view_renderer", "view_flow", "virtual_path", "current_template"} {
		actions["reserved_"+key] = [2]string{
			strings.ReplaceAll(list, "@items", "@"+key), strings.ReplaceAll(block, "@items", "@"+key),
		}
	}
	files["app/views/items/variant.json.erb"] = "unrelated"
	var registered routes.Registry
	add := func(target string) {
		registered.Routes = append(registered.Routes, routes.Route{Method: "GET", Target: target, Path: "/items"})
	}
	controller := "class ItemsController < ActionController::Base\n"
	for action, test := range actions {
		controller += "def " + action + "; " + test[0] + "; end\n"
		if test[1] != "" {
			files["app/views/items/"+action+".json.jbuilder"] = test[1]
		}
		add("items#" + action)
	}
	files["app/controllers/items_controller.rb"] = controller + "end"
	files["app/controllers/no_views_controller.rb"] = "class NoViewsController < ActionController::API; def index; " + list + "; end; end"
	files["app/views/no_views/index.json.jbuilder"] = block
	add("no_views#index")
	report, err := Inspect(railsActionFiles(t, files), registered)
	if err != nil || len(report.Issues) != len(registered.Routes)-2 || len(report.Endpoints) != 2 {
		t.Fatal(report, err)
	}
	for _, e := range report.Endpoints {
		switch e.Route.Target {
		case "items#index":
			want := []endpoint.Field{{Name: "id", Kind: "integer"}, {Name: "title", Kind: "string", Nullable: true}}
			if e.Kind != "list" || e.SQL != "SELECT [id], [label] FROM [items] ORDER BY [id] ASC" || !reflect.DeepEqual(e.Fields, want) {
				t.Fatal(e)
			}
		case "items#one":
			if e.Kind != "one" || e.Fields[0].Name != "title" || e.MissingStatus != 404 {
				t.Fatal(e)
			}
		default:
			t.Fatal(e)
		}
	}
}
