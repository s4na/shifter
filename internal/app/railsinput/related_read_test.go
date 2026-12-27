package railsinput

import (
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/routes"
)

func TestCollectionRequiresTheCheckedParentAndKnownJoin(t *testing.T) {
	const source = `class BooksController < ActionController::API
 def index
   shelf = Shelf.find_by(id: params[:shelf_id])
   if shelf
     render json: shelf.books.order(:id), only: [:title]
   else
     render json: { error: "no shelf" }, status: 404
   end
 end
end`
	files := map[string]string{
		"db/schema.rb": `ActiveRecord::Schema.define do
  create_table "shelves" do |t|
    t.string "name"
  end
  create_table "books" do |t|
    t.integer "shelf_id"
    t.string "title"
  end
end`,
		"app/models/book.rb":  "class Book < ActiveRecord::Base; belongs_to :shelf; end",
		"app/models/shelf.rb": "class Shelf < ActiveRecord::Base; has_many :books; end",
	}
	cases := map[string][2]string{
		"good":     {},
		"other":    {"shelf.books", "@other.books"},
		"action":   {"shelf.books", "shelf.books.update_all(title: 'new')"},
		"missing":  {"status: 404", "status: 200"},
		"empty":    {`render json: { error: "no shelf" }, status: 404`, "head :not_found"},
		"relation": {"shelf.books", "Book.all"},
		"lookup":   {"id: params", "name: params"},
		"method":   {"shelf.books", "shelf.books(true)"},
		"guard":    {"if shelf", "if allowed?"},
		"filter":   {"order(:id)", "where(hidden: true)"},
		"load":     {"shelf.books", "shelf.books.first"},
	}
	var registered routes.Registry
	for name, replacement := range cases {
		klass := strings.ToUpper(name[:1]) + name[1:] + "Controller"
		s := strings.Replace(source, "BooksController", klass, 1)
		files["app/controllers/"+name+"_controller.rb"] = strings.Replace(s, replacement[0], replacement[1], 1)
		registered.Routes = append(registered.Routes, routes.Route{Method: "GET", Path: "/shelves/:shelf_id/books", Target: name + "#index"})
	}
	report, err := Inspect(railsActionFiles(t, files), registered)
	if err != nil || len(report.Endpoints) != 1 || len(report.Issues) != len(cases)-1 {
		t.Fatal(report, err)
	}
	e := report.Endpoints[0]
	if e.Route.Target != "good#index" || e.ParentTable != "shelves" || e.MissingStatus != 404 || e.Kind != "list" ||
		e.SQL != "SELECT [title] FROM [books] WHERE [shelf_id] = ? ORDER BY [id] ASC" || len(e.Args) != 1 || e.Args[0].Name != "shelf_id" {
		t.Fatal(e)
	}
	for _, mutation := range [][3]string{
		{"app/models/shelf.rb", "has_many :books", "has_many :books, -> { limit(1) }"},
		{"app/models/book.rb", "belongs_to :shelf", "after_find :log_view"},
		{"db/schema.rb", "t.integer", "t.string"},
		{"db/schema.rb", "t.string \"name\"", "t.string \"books\""},
		{"app/models/shelf.rb", "has_many :books", "has_many :books, through: :shop"},
	} {
		path := mutation[0]
		before := files[path]
		files[path] = strings.Replace(before, mutation[1], mutation[2], 1)
		report, err := Inspect(railsActionFiles(t, files), routes.Registry{Report: routes.Report{Routes: []routes.Route{e.Route}}})
		if err != nil || len(report.Endpoints) > 0 || len(report.Issues) == 0 {
			t.Fatal(mutation, report, err)
		}
		files[path] = before
	}
}
