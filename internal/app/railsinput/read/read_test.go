package read_test

import (
	"testing"

	"github.com/s4na/shifter/internal/app/railsinput/read"
	"github.com/s4na/shifter/internal/railsparse"
	"github.com/s4na/shifter/internal/records"
	"github.com/s4na/shifter/internal/source/ruby"
)

func TestReadActionWithoutAnApplication(t *testing.T) {
	program := railsparse.WithSyntax(read.Program(), `
output = JSON.parse(STDIN.read).map do |source|
  tree = Prism.parse(source)
  abort "bad fixture" unless tree.success?
  RecordRead.new(nil, {}, {}, ActionController::API).compile([], tree.value.statements.body)
rescue Unsupported
  nil
end
puts JSON.generate(output)
`)
	inputs := []string{
		"head :no_content",
		"render json: { label: 'A' }, status: :accepted",
		"render plain: 'hello'",
		"side_effect!; head :no_content",
		"render plain: 'missing', status: 204",
		"render json: { label: 'A' }, only: :label",
	}
	type output struct {
		Kind   string
		Status int
		Body   any
	}
	got, err := ruby.Parse[[]*output]("GET response analysis", program, inputs)
	if err != nil || len(got) != len(inputs) {
		t.Fatal(got, err)
	}
	if got[0] == nil || got[0].Kind != "empty" || got[0].Status != 204 ||
		got[1] == nil || got[1].Kind != "json" || got[1].Status != 202 ||
		got[2] == nil || got[2].Kind != "text" || got[2].Body != "hello" {
		t.Fatal(got)
	}
	for i, out := range got[3:] {
		if out != nil {
			t.Fatal(inputs[i+3], out)
		}
	}
}

func TestAssociationsUseOnlyModelFiles(t *testing.T) {
	files := map[string]string{
		"app/controllers/books_controller.rb": "has_many(",
		"app/models/book.rb":                  "class Book < ActiveRecord::Base; belongs_to :shelf; end",
		"app/models/shelf.rb":                 "class Shelf < ActiveRecord::Base; has_many :books; end",
	}
	if found, err := read.Associations(files, nil); err != nil || len(found) != 0 {
		t.Fatal(found, err)
	}
	id := records.Column{Name: "id", Kind: "integer"}
	tables := []records.Table{
		{Name: "shelves", Key: "id", Columns: []records.Column{id}},
		{Name: "books", Key: "id", Columns: []records.Column{id, {Name: "shelf_id", Kind: "integer"}}},
	}
	found, err := read.Associations(files, tables)
	if err != nil || len(found) != 2 {
		t.Fatal(found, err)
	}
}
