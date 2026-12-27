package railsinput

import (
	"slices"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/router"
)

func TestPresenceWritesAndLoader(t *testing.T) {
	root := railsActionFiles(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  resources :notes, only: [:index, :create, :update, :destroy]
  patch "/revise/:key", to: "notes#revise"
end`,
		"db/schema.rb": `ActiveRecord::Schema.define do
  create_table "notes" do |t|
    t.string "title"
    t.string "author"
    t.string "code"
  end
end`,
		"app/models/note.rb": `class Note < ActiveRecord::Base
  validates :author, presence: true
  validates :title, :code, presence: true
end`,
		"app/controllers/notes_controller.rb": `class NotesController < ActionController::API
  before_action :load_note, only: [:update, :destroy]
  def index
    render json: Note.order(:id)
  end
  def create
    row = Note.new(note_params)
    if row.save
      render json: row, status: :created
    else
      render json: row.errors, status: :unprocessable_entity
    end
  end
  def update
    if @row.update(note_params)
      render json: @row
    else
      render json: @row.errors, status: 422
    end
  end
  def revise
    row = Note.find(params[:key])
    if row.update(params.expect(note: [:title]))
      render json: row, status: 200
    else
      render status: 422, json: row.errors
    end
  end
  def destroy
    @row.destroy!
    head :no_content
  end
  private
  def note_params
    params.require(:note).permit(:title, :author, :code)
  end
  def load_note
    @row = Note.find(params[:id])
  end
end`,
	})
	routes, err := router.InspectRegistry("to-go", root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Inspect(root, routes)
	if err != nil || len(got.Issues) != 0 || len(got.Endpoints) != 6 {
		t.Fatal(err, got)
	}
	for _, e := range got.Endpoints {
		if err := e.Validate(); err != nil {
			t.Fatal(err, e)
		}
		w := e.Write
		if e.Route.Method == "GET" {
			if e.Kind != "list" || w != nil {
				t.Fatal(e)
			}
			continue
		}
		if w == nil {
			t.Fatal(e)
		}
		if e.Route.Method == "DELETE" {
			if w.Action != "destroy" || w.RequiredStrings != nil {
				t.Fatal(w)
			}
			continue
		}
		if !slices.Equal(w.RequiredStrings, []string{"author", "title", "code"}) || !w.Record || w.Filter == nil {
			t.Fatal(w)
		}
		switch e.Route.Target {
		case "notes#create":
			if e.Status != 201 || w.Action != "create" || w.Filter.Root != "note" {
				t.Fatal(e, w)
			}
		case "notes#update":
			if e.Status != 200 || w.Action != "update" || w.PathKey != "id" {
				t.Fatal(e, w)
			}
		case "notes#revise":
			if e.Status != 200 || w.Action != "update" || w.PathKey != "key" || w.Filter.Mode != "expect" {
				t.Fatal(e, w)
			}
		default:
			t.Fatal(e)
		}
	}
}

func TestPresenceRejectsUnknownEffects(t *testing.T) {
	const create = `@row = Item.new(permitted)
    if @row.save
      render json: @row, status: :created
    else
      render json: @row.errors, status: 422
    end`
	const update = `@row = Item.find(params[:id])
    if @row.update(permitted)
      render json: @row
    else
      render json: @row.errors, status: 422
    end`
	const validation = "validates :title, presence: true"
	files := map[string]string{}
	var registered routes.Registry
	var schema strings.Builder
	schema.WriteString("ActiveRecord::Schema.define do\n")
	add := func(name, verb, body, model, column string) {
		class := strings.ToUpper(name[:1]) + name[1:] + "Item"
		files["app/models/"+name+"_item.rb"] = "class " + class + " < ActiveRecord::Base\n" + model + "\nend"
		files["app/controllers/"+name+"_controller.rb"] = "class " + class + "Controller < ActionController::API\ndef submit\n" + strings.ReplaceAll(body, "Item.", class+".") + "\nend\nprivate\ndef permitted; params.require(:item).permit(:title); end\nend"
		schema.WriteString("create_table \"" + name + "_items\" do |t|\n t." + column + "\nend\n")
		registered.Routes = append(registered.Routes, routes.Route{Method: verb, Target: name + "_item#submit", Path: "/" + name + "/:id"})
	}
	const field = `string "title"`
	for name, change := range map[string][2]string{
		"skip":      {"@row.save", "@row.save(validate: false)"},
		"bang":      {"@row.save", "@row.save!"},
		"other":     {"@row.save", "other.save"},
		"block":     {"@row.save", "@row.save { audit }"},
		"tail":      {"status: 422", "status: 422; notify"},
		"effect":    {"status: :created", "status: :created; audit"},
		"partial":   {"@row.errors", "@row.errors.full_messages"},
		"different": {"@row.errors", "other.errors"},
		"payload":   {"@row, status", "other, status"},
		"missing":   {"else", "elsif guard"},
		"status":    {"422", "400"},
		"success":   {":created", "200"},
		"argument":  {"new(permitted)", "new(params)"},
		"before":    {"@row =", "authorize; @row ="},
		"after":     {"end", "end; archive"},
		"extra":     {"status: 422", "status: 422, only: :title"},
		"state":     {"@row", "@_secret"},
	} {
		add(name, "POST", strings.ReplaceAll(create, change[0], change[1]), validation, field)
	}
	for name, model := range map[string]string{
		"none":      "",
		"option":    validation + ", allow_nil: true",
		"condition": validation + ", if: :enabled?",
		"duplicate": validation + "; " + validation,
		"custom":    "validates :title, presence: { message: 'custom' }",
		"callback":  validation + "; before_save :notify",
		"second":    validation + "; validates :title, uniqueness: true",
		"unknown":   "validates :missing, presence: true",
		"disabled":  "validates :title, presence: false",
	} {
		add(name, "POST", create, model, field)
	}
	add("customized", "POST", create, validation, field)
	files["app/models/custom_validator.rb"] = "class CustomizedItem::PresenceValidator; end"
	add("alternative", "POST", create, validation, field)
	files["app/models/other_validator.rb"] = "module AlternativeItem::PresenceValidator; end"
	add("number", "POST", create, validation, `integer "title"`)
	add("defaulted", "POST", create, validation, field+`, default: "seed"`)
	add("bypass", "PATCH", `row = Item.find(params[:id]); row.update!(permitted); render json: row`, validation, field)
	add("lookup", "PATCH", strings.Replace(update, "find(", "find_by(", 1), validation, field)
	add("changed", "PATCH", strings.Replace(update, "@row.update", "other.update", 1), validation, field)
	add("plain", "POST", create, validation, field)
	add("preset", "PUT", update, validation, field+`, default: "seed"`)
	files["db/schema.rb"] = schema.String() + "end"
	report, err := Inspect(railsActionFiles(t, files), registered)
	if err != nil || len(report.Endpoints) != 2 || len(report.Issues) != len(registered.Routes)-2 {
		t.Fatal(err, report)
	}
	if report.Endpoints[0].Route.Target != "plain_item#submit" || report.Endpoints[1].Route.Target != "preset_item#submit" {
		t.Fatal(report)
	}
}
