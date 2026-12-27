package railsinput

import (
	"reflect"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/railsinput/catalog"
	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/records"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/router"
)

func TestRailsWriteActions(t *testing.T) {
	root := railsActionFiles(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  resources :labels, only: [:index, :create, :update, :destroy]
  post "/quick", to: "labels#quick"
  post "/silent", to: "labels#silent"
  patch "/change/:key", to: "labels#change"
  delete "/remove/:key", to: "labels#remove"
end`,
		"app/controllers/application_controller.rb": `class ApplicationController < ActionController::API
end`,
		"app/controllers/labels_controller.rb": `class LabelsController < ApplicationController
  def index
    render json: Label.order(:id)
  end

  def create
    @label = Label.create!(label_params)
    render json: @label, status: :created
  end

  def update
    label = Label.find(params[:id])
    label.update!(params.require(:label).permit(:price, :visible))
    render json: label
  end

  def destroy
    label = Label.find(params[:id])
    label.destroy!
    head :no_content
  end

  def quick
    render json: Label.create!(params.expect(label: [:price])), status: 201
  end

  def silent
    Label.create!(label_params)
    head 204
  end

  private def price_params
    params.require(:label).permit(:price)
  end

  def change
    Label.find(params["key"]).update!(price_params)
    head :no_content
  end

  def remove
    Label.find(params[:key]).destroy
    head :no_content
  end

  private

  def label_params
    params.expect(label: [:name, :visible, :price])
  end
end`,
		"app/models/label.rb": `class Label < ActiveRecord::Base
end`,
		"db/schema.rb": `ActiveRecord::Schema.define do
  create_table "labels" do |t|
    t.string "name", null: false
    t.boolean "visible"
    t.float "price"
  end
end`,
	})
	registered, err := router.InspectRegistry("to-go", root)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Inspect(root, registered)
	if err != nil || len(p.Issues) != 0 || len(p.Endpoints) != 9 {
		t.Fatal(err, p)
	}
	for _, e := range p.Endpoints {
		if e.Route.Method == "GET" {
			if e.Kind != "list" || e.Write != nil {
				t.Fatal(e)
			}
			continue
		}
		if err := e.Validate(); err != nil {
			t.Fatal(err, e)
		}
		w := e.Write
		want := []endpoint.Field{{Name: "id", Kind: "integer"}, {Name: "name", Kind: "string"}, {Name: "visible", Kind: "boolean", Nullable: true}, {Name: "price", Kind: "float", Nullable: true}}
		if e.Kind != "write" || w.Table != "labels" || !reflect.DeepEqual(e.Fields, want) {
			t.Fatal(e)
		}
		if w.Record != (e.Status != 204) || w.Record != (e.ContentType == "application/json; charset=utf-8") {
			t.Fatal(e)
		}
		switch e.Route.Target {
		case "labels#create", "labels#quick":
			if e.Status != 201 || w.Action != "create" || w.Filter.Mode != "expect" {
				t.Fatal(e)
			}
		case "labels#update":
			if e.Status != 200 || w.Action != "update" || w.PathKey != "id" || w.Filter.Root != "label" || w.Filter.Mode != "require_permit" {
				t.Fatal(e)
			}
		case "labels#destroy":
			if e.Status != 204 || w.Action != "destroy" || w.PathKey != "id" || w.Filter != nil {
				t.Fatal(e)
			}
		case "labels#remove":
			if e.Status != 204 || w.Action != "destroy" || w.PathKey != "key" {
				t.Fatal(e)
			}
		case "labels#change":
			if e.Status != 204 || w.Filter.Name != "price_params" || w.PathKey != "key" || w.Filter.Mode != "require_permit" {
				t.Fatal(e)
			}
		case "labels#silent":
			if e.Status != 204 || w.Filter.Name != "label_params" || len(w.Filter.Fields[0].Fields) != 3 {
				t.Fatal(e)
			}
		default:
			t.Fatal(e)
		}
	}
}

func TestRailsWriteRejectsUnknownEffects(t *testing.T) {
	const create = "row = Label.create!(attributes_for_write); render json: row"
	files := map[string]string{"app/models/label.rb": "class Label < ActiveRecord::Base; end"}
	in := catalog.Input{}
	const safe = "  private\n  def attributes_for_write; params.expect(label: [:name]); end\n"
	label := records.Table{Name: "labels", Key: "id", Columns: []records.Column{{Name: "id", Kind: "integer"}, {Name: "name", Kind: "string"}}}
	in.Records.Tables = []records.Table{label}
	for _, spec := range []struct{ name, decl, column, kind string }{
		{"Guarded", "before_save :check_access", "", ""},
		{"Validated", "validates :name, presence: true", "", ""},
		{"Clock", "", "created_at", "integer"},
		{"Blob", "", "value", "binary"},
		{"Locked", "", "lock_version", "integer"},
		{"Event", "", "day", "datetime"},
		{"Typed", "", "type", "string"},
		{"Unsafe", "", "save", "string"},
		{"Altered", "", "value", "integer"},
	} {
		table := label
		table.Name = strings.ToLower(spec.name) + "s"
		if spec.column != "" {
			table.Columns = append(table.Columns, records.Column{Name: spec.column, Kind: spec.kind})
		}
		in.Records.Tables = append(in.Records.Tables, table)
		files["app/models/"+strings.ToLower(spec.name)+".rb"] = "class " + spec.name + " < ActiveRecord::Base; " + spec.decl + "; end"
	}
	check := func(name, verb, body string) {
		files["app/controllers/"+name+".rb"] = "class " + strings.ToUpper(name[:1]) + name[1:] + "Controller < ActionController::API\n" + body + "\nend"
		in.Routes.Routes = append(in.Routes.Routes, routes.Route{File: "config/routes.rb", Line: len(in.Routes.Routes) + 1, Path: "/labels/:id", Method: verb, Target: name + "#act"})
	}
	for name, body := range map[string]string{
		"internal":     "@_response = Label.create!(attributes_for_write); render json: @_response",
		"unfiltered":   "Label.create!(params); head 204",
		"unrestricted": "Label.create!(params.require(:label).permit!); head 204",
		"unknown":      "Label.create!(params.expect(label: [:unknown])); head 204",
		"primary":      "Label.create!(params.expect(label: [:id])); head 204",
		"ambiguous":    "Label.create!(params.expect(id: [:name])); head 204",
		"nested":       "Label.create!(params.expect(label: [name: []])); head 204",
		"extra":        "auth!; " + create,
		"predicate":    create + " if allowed?",
		"response":     "record = Label.create!(attributes_for_write); render json: other",
		"callback":     "Label.create!(attributes_for_write) { |row| audit(row) }; head 204",
		"projection":   create + ", only: :name",
		"unsupported":  "Label.create(attributes_for_write); head 204",
		"dynamic":      "Label.create!(attributes_for_write.merge(name: 'x')); head 204",
		"mismatch":     "Label.create!(params.expect(label: [:name])); head 204",
	} {
		check(name, "POST", "  def act; "+body+"; end\n"+safe)
	}
	for _, name := range []string{"Guarded", "Validated", "Clock", "Blob", "Locked", "Event", "Typed", "Unsafe", "Altered"} {
		check(strings.ToLower(name), "POST", "  def act; "+strings.Replace(create, "Label", name, 1)+"; end\n"+safe)
	}
	files["app/models/extra.rb"] = "class Extra; Altered.before_save :check; end"
	check("private", "POST", "  private\n  def act; "+create+"; end\n"+safe)
	check("privateinline", "GET", "  private def act; render json: {}; end")
	check("hidden", "GET", "  private\n  def act; render json: {}; end")
	check("before", "POST", "  before_action :authenticate\n  def act; "+create+"; end\n"+safe)
	check("browser", "POST", "  def act; "+create+"; end\n"+safe)
	files["app/controllers/browser.rb"] = strings.Replace(files["app/controllers/browser.rb"], "ActionController::API", "ActionController::Base", 1)
	check("helper", "POST", "  def act; "+create+"; end\n  private\n  def attributes_for_write; require_auth; params.expect(label: [:name]); end")
	check("shadow", "POST", "  def act; "+create+"; end\n"+safe+"  def params; malicious; end")
	check("unseen", "PATCH", "  def act; row=Label.find(params[:other]); row.update!(attributes_for_write); head 204; end\n"+safe)
	check("wrong", "PUT", "  def act; row=Label.find(params[:id]); other.update!(attributes_for_write); head 204; end\n"+safe)
	check("chain", "PATCH", "  def act; Label.visible.find(params[:id]).update!(attributes_for_write); head 204; end\n"+safe)
	check("changed", "DELETE", "  def act; row=Label.find(params[:id]); row.destroy!; render json: row; end")
	check("missing", "DELETE", "  def act; Label.destroy(params[:id]); head 204; end")
	root := railsActionFiles(t, files)
	report, err := params.Rails(root)
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range report.Filters {
		if f.File == "app/controllers/mismatch.rb" && f.Method == "act" {
			report.Filters[i].Fields[0].Fields[0].Key = "id"
		}
	}
	in.Params = report
	got, err := readActions(root, in)
	if err != nil || len(got.Endpoints) != 0 || len(got.Issues) != len(in.Routes.Routes) {
		t.Fatal(err, got.Endpoints, len(got.Issues))
	}
}

func TestRailsPrefixedWriteConflict(t *testing.T) {
	root := railsActionFiles(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  post "/~:group", to: "labels#create"
  post "/~:label", to: "labels#create"
  post "/item-:label", to: "labels#save"
end`,
		"app/controllers/labels_controller.rb": `class LabelsController < ActionController::API
  def create
    Label.create!(params.expect(label: [:name]))
    head 204
  end
  def save
    Label.create!(params.require(:label).permit(:name))
    head 204
  end
end`,
		"app/models/label.rb": "class Label < ActiveRecord::Base; end",
		"db/schema.rb": `ActiveRecord::Schema[8.1].define do
  create_table "labels" do |t|
    t.string "name"
  end
end`,
	})
	reg, err := router.InspectRegistry("to-go", root)
	if err != nil || len(reg.Routes) != 3 || len(reg.Issues) != 0 {
		t.Fatal(reg, err)
	}
	p, err := Inspect(root, reg)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Endpoints) != 1 || p.Endpoints[0].Route.Path != "/~:group" || len(p.Issues) != 2 {
		t.Fatalf("prefixed write conflict: got %d endpoints, %d issues", len(p.Endpoints), len(p.Issues))
	}
	for _, issue := range p.Issues {
		if !strings.Contains(issue.Reason, "ambiguous parameter root") {
			t.Fatal(issue)
		}
	}
	spec := p.Endpoints[0]
	spec.Route = reg.Routes[1]
	if err := spec.Validate(); err == nil {
		t.Fatal("accepted a conflicting root in the generated plan")
	}
}
