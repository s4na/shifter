package railsinput

import (
	"reflect"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/routes"
)

func TestPrimaryKeyReadNeedsAnExplicitMissingRecordResponse(t *testing.T) {
	const find = "Item.find(params[:id])"
	const lookup = "item = " + find + "; render json: item, only: :label"
	const missing = "render json: {error: 'missing'}, status: :not_found"
	const rescue = "; rescue ActiveRecord::RecordNotFound; " + missing
	const show = lookup + rescue
	const model = "class Item < ActiveRecord::Base; end"
	const schema = "ActiveRecord::Schema.define { create_table('items') { |t| t.string 'label' } }"

	cases := map[string]string{
		"local":      show,
		"inline":     "render json: " + find + ", except: :id" + rescue,
		"instance":   "begin; @item = " + find + "; render json: @item, only: [:label]" + rescue + "; end",
		"unhandled":  lookup,
		"unguarded":  "render json: Item.find_by(id: params[:id])" + rescue,
		"unrelated":  "item = " + find + "; render json: @other" + rescue,
		"mutable":    "@_request = " + find + "; render json: @_request" + rescue,
		"extra":      "log!; " + show,
		"hidden":     lookup + "; log!" + rescue,
		"block":      "render json: Item.find(params[:id]) { log! }" + rescue,
		"unknown":    "render json: Item.find(params[:key])" + rescue,
		"scope":      "render json: Item.all.find(params[:id])" + rescue,
		"array":      "render json: Item.find([params[:id]])" + rescue,
		"multiple":   "render json: Item.find(params[:id], 2)" + rescue,
		"fallback":   lookup + "; rescue; " + missing,
		"broad":      lookup + "; rescue StandardError; " + missing,
		"additional": show + "; rescue KeyError; head :not_found",
		"other":      lookup + "; rescue ActiveRecord::RecordNotFound, KeyError; " + missing,
		"dynamic":    lookup + "; rescue ActiveRecord::RecordNotFound; render json: current_user, status: 404",
		"wrong":      strings.Replace(show, ":not_found", "400", 1),
		"ensure":     show + "; ensure; log!",
		"else":       show + "; else; log!",
		"ignored":    show + "; log!",
	}

	var methods strings.Builder
	var registered routes.Registry
	for key, body := range cases {
		action := "check_" + key
		methods.WriteString("def " + action + "; " + body + "; end\n")
		registered.Routes = append(registered.Routes, routes.Route{
			Method: "GET", Path: "/items/" + key + "/:id", Target: "items#" + action,
		})
	}
	controller := "class ItemsController < ActionController::API\n" + methods.String() + "end"
	files := map[string]string{
		"app/models/item.rb": model, "db/schema.rb": schema,
		"app/controllers/items_controller.rb": controller,
	}
	report, err := Inspect(railsActionFiles(t, files), registered)
	if err != nil || len(report.Endpoints) != 3 || len(report.Issues) != len(cases)-3 {
		t.Fatal(report, err)
	}
	for _, e := range report.Endpoints {
		switch e.Route.Target {
		case "items#check_local", "items#check_instance", "items#check_inline":
		default:
			t.Fatal("unexpected translation", e.Route)
		}
		if e.Kind != "one" || e.Status != 200 || e.MissingStatus != 404 ||
			e.SQL != "SELECT [label] FROM [items] WHERE [id] = ? LIMIT 1" ||
			!reflect.DeepEqual(e.Args, []endpoint.Param{{Name: "id", Kind: "rails_integer"}}) ||
			!reflect.DeepEqual(e.Missing, map[string]any{"error": "missing"}) {
			t.Fatal(e)
		}
	}
	files["app/models/other.rb"] = "module ItemsController::ActiveRecord; end"
	shadowed, err := Inspect(railsActionFiles(t, files), registered)
	if err != nil || len(shadowed.Endpoints) != 0 || len(shadowed.Issues) != len(cases) {
		t.Fatal(shadowed, err)
	}
}
