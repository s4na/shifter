package railsinput

import (
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/routes"
)

func TestLoaderRequiresAnExactCallbackAndResponse(t *testing.T) {
	const lookup = "@item = Item.find_by(id: params[:id])"
	const guard = "render json: {error: 'missing'}, status: 404 unless @item"
	const body = lookup + "; " + guard
	const decl = "before_action :load_item, only: :show"
	const render = "render json: @item, only: [:id]"
	files := map[string]string{
		"app/models/item.rb": "class Item < ActiveRecord::Base; end",
		"db/schema.rb": `ActiveRecord::Schema.define do
  create_table "items" do |t|
    t.string "label"
  end
end`,
	}
	cases := map[string][3]string{
		"guarded":     {decl, body, render},
		"plain":       {"before_action :load_item, except: [:other]", lookup, render},
		"auth":        {decl, "authenticate!; " + body, render},
		"double":      {decl + "; before_action :authorize", body, render},
		"conditional": {decl + ", if: :allowed?", body, render},
		"foreign":     {decl, body, "render json: @other"},
		"replaced":    {decl, body, "@item=Item.first; " + render},
		"inverted":    {decl, strings.Replace(body, "unless", "if", 1), render},
		"skip":        {decl + "; skip_before_action :load_item", body, render},
		"missing":     {decl, lookup + "; " + strings.Replace(guard, "@item", "@other", 1), render},
		"changed":     {decl, body + "; audit!", render},
		"different":   {decl, strings.Replace(body, "404", "400", 1), render},
		"create":      {decl, "@item = Item.create!(params[:item])", render},
		"state":       {decl, "@_request = Item.first", "render json: @_request"},
		"unknown":     {"before_action :load_item, except: :hidden", lookup, render},
		"ignored":     {decl, "authorize!", "render json: {}"},
		"block":       {"before_action { authorize! }", body, render},
		"variable":    {decl, "item = Item.first", "render json: item"},
	}
	var registered routes.Registry
	for name, test := range cases {
		class := strings.ToUpper(name[:1]) + name[1:] + "Controller"
		files["app/controllers/"+name+"_controller.rb"] = "class " + class + " < ActionController::API\n" +
			test[0] + "\ndef show; " + test[2] + "; end\ndef other; head 204; end\nprivate\ndef load_item; " + test[1] + "; end\nend"
		registered.Routes = append(registered.Routes, routes.Route{Method: "GET", Target: name + "#show", Path: "/items/:id"})
	}
	report, err := Inspect(railsActionFiles(t, files), registered)
	if err != nil || len(report.Endpoints) != 2 || len(report.Issues) != len(cases)-2 {
		t.Fatal(report, err)
	}
	for _, e := range report.Endpoints {
		if e.Kind != "one" || e.Status != 200 || e.SQL != "SELECT [id] FROM [items] WHERE [id] = ? LIMIT 1" {
			t.Fatal(e)
		}
		if !(e.Route.Target == "guarded#show" && e.MissingStatus == 404 || e.Route.Target == "plain#show" && e.MissingStatus == 200) {
			t.Fatal(e)
		}
	}
}
