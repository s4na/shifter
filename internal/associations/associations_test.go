package associations

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const layout = `ActiveRecord::Schema.define do
  create_table "shelves" do |t|
    t.string "code", null: false
  end
  create_table "books" do |t|
    t.integer "shelf_id"
    t.integer "location_id"
    t.string "title"
    t.boolean "listed"
    t.string "shelf_code"
  end
end
`

const models = `class ApplicationRecord < ActiveRecord::Base
  primary_abstract_class
end

module Catalogued
  extend ActiveSupport::Concern
  included do
    has_many :books, -> { where(listed: true).where.not(title: nil).order(title: :desc).limit(2) }, dependent: :destroy
  end
end

class Shelf < ApplicationRecord
  include Catalogued
  has_many :stored, -> { order(:id) }, class_name: "Book", inverse_of: :location
  has_one :oldest, -> { order(:id) }, class_name: "Book", foreign_key: "shelf_id"
  has_many :by_code, -> { where(title: "reader's ?").order(:id) }, class_name: "Book", primary_key: :code, foreign_key: :shelf_code
end

class Book < ApplicationRecord
  belongs_to :shelf, optional: true
  belongs_to :location, class_name: "Shelf"
  belongs_to :place, class_name: "Shelf", foreign_key: :shelf_code, primary_key: "code"
end
`

func put(t *testing.T, root, name, src string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) string {
	dir := t.TempDir()
	put(t, dir, "db/schema.rb", layout)
	put(t, dir, "app/models/library.rb", models)
	return dir
}

func TestAssociationReads(t *testing.T) {
	dir := fixture(t)
	report, err := Rails(dir)
	if err != nil || len(report.Issues) > 0 || len(report.Associations) != 7 {
		t.Fatal(err, report)
	}
	first := report.Associations[0]
	if first.Name != "Shelf#books" || first.OwnerKey != "id" || first.TargetKey != "shelf_id" || first.KeyType != "integer" || len(first.Omitted) != 1 || first.Omitted[0] != "dependent" {
		t.Fatal(first)
	}
	files, err := Generate(report, false)
	if err != nil {
		t.Fatal(err)
	}
	bad := first
	bad.SQL += "; DELETE FROM books"
	if _, err := Generate(Report{Associations: []Association{bad}}, true); err == nil {
		t.Fatal("accepted additional statement")
	}
	out := t.TempDir()
	for name, src := range files {
		put(t, out, name, string(src))
	}
	put(t, out, "go.mod", "module example.invalid/library\n\ngo 1.26")
	// Capture the values actually passed to database/sql. Execute them on
	// the same SQLite database as Active Record, without a Go driver install.
	put(t, out, "cmd/main.go", `package main

import (
    "context"
    "database/sql"
    "encoding/json"
    "os"
    library "example.invalid/library"
)

type recorder struct{}
func(recorder) QueryContext(ctx context.Context,q string, args ...any)(*sql.Rows,error){
    return nil,json.NewEncoder(os.Stdout).Encode([]any{q,args})
}
func main(){
    for _,tc:=range []struct{name string; key any}{
        {"Shelf#books",1},{"Shelf#books",2},{"Shelf#books",3},
        {"Shelf#stored",1},{"Shelf#oldest",1},{"Shelf#oldest",3},
        {"Shelf#by_code","a'"},{"Shelf#by_code","x' OR 1=1 --"},
        {"Book#shelf",1},{"Book#shelf",nil},{"Book#place","a'"},
    }{
        if _,err:=library.Lookup(context.Background(),recorder{},tc.name,tc.key);err!=nil{panic(err)}
    }
    if _,err:=library.Lookup(context.Background(),recorder{},"Shelf#books","1");err==nil{panic("unexpected key")}
    if _,err:=library.Lookup(context.Background(),recorder{},"unknown",nil);err==nil{panic("unexpected name")}
}
`)
	run := exec.CommandContext(t.Context(), "go", "run", "-mod=readonly", "./cmd")
	run.Dir = out
	run.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local")
	captured, err := run.CombinedOutput()
	if err != nil {
		t.Fatal(err, string(captured))
	}
	// Run only the synthetic Ruby declarations written above.
	compare := exec.CommandContext(t.Context(), "ruby", "-ractive_record", "-rjson", "-e", `
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
ActiveRecord::Schema.verbose = false
load "db/schema.rb"
load "app/models/library.rb"
db = ActiveRecord::Base.connection
db.execute("INSERT INTO shelves VALUES (1,'a'''),(2,'b'),(3,'c')")
db.execute("INSERT INTO books (id,shelf_id,title,listed,shelf_code) VALUES
  (1,1,'x',1,'b'),(2,1,'z',1,'b'),(3,1,NULL,1,NULL),(4,1,'y',1,'a'''),
  (5,2,'reader''s ?',0,'a'''),(6,NULL,'other',1,NULL),(7,2,'w',1,'c')")
db.execute("UPDATE books SET location_id=1 WHERE id IN (5,7)")
a,b,c = Shelf.order(:id).to_a
checks = [a.books.to_a, b.books.to_a, c.books.to_a, a.stored.to_a, [a.oldest], [c.oldest].compact,
          a.by_code.to_a, [], [Book.find(1).shelf], [Book.find(6).shelf].compact, [Book.find(5).place]]
results = STDIN.each_line.map do |line|
  sql, args = JSON.parse(line)
  db.raw_connection.execute(sql, args).map { |row| row.fetch("id") }
end
expected = checks.map { |records| records.map(&:id) }
abort [results, expected].inspect unless expected == results
`)
	compare.Dir = dir
	compare.Stdin = strings.NewReader(string(captured))
	if b, err := compare.CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
}

func TestUnresolvedAssociations(t *testing.T) {
	dir := fixture(t)
	put(t, dir, "app/models/library.rb", `class Shelf < ActiveRecord::Base
  has_many :books, -> { where(listed: visible) }
  has_many :single, ->(owner) { where(title: owner.code) }, class_name: "Book"
  has_many :wrong, -> { order(unknown: :desc) }, class_name: "Book"
  has_many :mismatch, class_name: "Book", foreign_key: :title
  has_one :preview, -> { where(shelf_id: 2) }, class_name: "Book"
  has_many :other, class_name: "Book", through: :shelves
  has_many :duplicate, class_name: "Book"
  has_many :duplicate, class_name: "Book"
  has_one :override, class_name: "Book"
  def override = nil
  has_many :sometimes, class_name: "Book" if ready?
  has_many :unmapped
  has_and_belongs_to_many :items
  has_one :safe, class_name: "Book"
end
class Book < ActiveRecord::Base
  belongs_to :subject, polymorphic: true
end
`)
	t.Setenv("RUBYOPT", "-rmissing_startup")
	report, err := Rails(dir)
	if err != nil || len(report.Issues) != 13 || len(report.Associations) != 1 || report.Associations[0].Name != "Shelf#safe" {
		t.Fatal(err, report)
	}
	for _, issue := range report.Issues {
		if issue.File == "" || issue.Line <= 0 || issue.Reason == "" {
			t.Fatal(issue)
		}
	}
	if _, err := Generate(report, false); err == nil {
		t.Fatal("missing diagnostics")
	}
	files, err := Generate(report, true)
	if err != nil {
		t.Fatal(err)
	}
	var parsed Report
	if err := json.Unmarshal(files["associations.json"], &parsed); err != nil || len(parsed.Issues) != len(report.Issues) {
		t.Fatal(err, parsed)
	}
	for _, path := range []string{"app/models", "db/schema.rb"} {
		if err := os.Symlink(filepath.Join(dir, path), filepath.Join(dir, "app/models/link.rb")); err != nil {
			t.Fatal(err)
		}
		if _, err := Rails(dir); err == nil {
			t.Fatal("followed link")
		}
		if err := os.Remove(filepath.Join(dir, "app/models/link.rb")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGuardAssociationContext(t *testing.T) {
	for name, extra := range map[string]string{
		"default":            "default_scope { where(listed: true) }",
		"custom reader":      "def shelf_id = 42",
		"unresolved include": "include Unknown",
		"inherited scope":    "include Restricted",
		"explicit include":   "self.include Restricted",
		"explicit prepend":   "self.prepend Restricted",
		"explicit reader":    "self.define_method(:shelf_id) { 42 }",
		"nested mapping":     "self.table_name = choose_table if custom?",
		"runtime field":      "encrypts :shelf_id",
		"second declaration": "end; class Book",
		"custom key":         "has_many :other, -> { order(:label) }, through: :missing; self.primary_key = :title",
	} {
		t.Run(name, func(t *testing.T) {
			dir := fixture(t)
			put(t, dir, "app/models/library.rb", `module Restricted
  extend ActiveSupport::Concern
  included do
    default_scope { where(listed: true) }
  end
end
class Shelf < ActiveRecord::Base
  has_many :books
end
class Book < ActiveRecord::Base
  `+extra+`
end
`)
			r, err := Rails(dir)
			if err != nil || len(r.Associations) != 0 || len(r.Issues) == 0 {
				t.Fatal(err, r)
			}
			if _, err := Generate(r, true); err == nil {
				t.Fatal("empty generation")
			}
		})
	}
}

func TestNamespacedAssociation(t *testing.T) {
	dir := fixture(t)
	put(t, dir, "db/schema.rb", strings.Replace(layout, `create_table "books"`, `create_table "reading_books"`, 1))
	put(t, dir, "app/models/library.rb", `module Reading
  def self.table_name_prefix = "reading_"
  class Book < ActiveRecord::Base
    belongs_to :shelf
  end
end
class Shelf < ActiveRecord::Base
  has_many :books, class_name: "Reading::Book"
end`)
	report, err := Rails(dir)
	if err != nil || len(report.Issues) != 0 || len(report.Associations) != 2 {
		t.Fatal(err, report)
	}
	if report.Associations[0].OwnerTable != "reading_books" || report.Associations[1].TargetTable != "reading_books" {
		t.Fatal(report)
	}
}

func TestOverriddenAssociationReader(t *testing.T) {
	for _, replacement := range []string{
		"alias books listed", "alias :books :listed", "alias_method :books, :listed",
		"attr_reader :other, :books", "self.attr_accessor :other, 'books'", "attr :books",
		"include CustomBooks", "alias_attribute :books, :id", "attr_reader reader_name",
	} {
		t.Run(replacement, func(t *testing.T) {
			dir := fixture(t)
			put(t, dir, "app/models/library.rb", `module CustomBooks
  attr_accessor :books
end
class Shelf < ActiveRecord::Base
  has_many :books
  def listed = Book.where(listed: true)
  `+replacement+`
end
class Book < ActiveRecord::Base
end
`)
			r, err := Rails(dir)
			if err != nil || len(r.Associations) != 0 || len(r.Issues) != 1 {
				t.Fatal(err, r)
			}
		})
	}
}
