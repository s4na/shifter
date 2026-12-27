package queries

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestConvertedSelect(t *testing.T) {
	dir := t.TempDir()
	sourceFile(t, dir, "reads.go", `package stock
func First() {db.QueryRow("SELECT title, rank FROM trays WHERE title=? ORDER BY rank") }
func List() {db.Query("SELECT rank, title FROM trays WHERE rank >= ? ORDER BY rank", n) }
func Note() {db.QueryRow("SELECT '#{abort}', x FROM trays WHERE x=?", value) }
func Offset() {db.QueryRowContext(ctx,"SELECT rank FROM trays ORDER BY rank LIMIT ? OFFSET ?; ",n,skip)}
func One() {db.QueryRow("SELECT abs(rank) FROM trays;")}
func Top() {db.QueryRow("SELECT title, rank FROM trays WHERE title=? ORDER BY rank",title) }
`)
	report, err := Go(dir)
	if err != nil || len(report.Queries) != 5 || len(report.Issues) != 1 {
		t.Fatalf("%v %+v", err, report)
	}
	if _, err := Generate("to-rails", report, false); err == nil {
		t.Fatal("unreported gap")
	}
	files, err := Generate("to-rails", report, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "shifted_queries.rb"), files["shifted_queries.rb"], 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "ruby", "-e", `
require_relative "shifted_queries"
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
db = ActiveRecord::Base.connection
db.execute("CREATE TABLE trays (rank INTEGER, title TEXT, x BLOB)")
db.execute("INSERT INTO trays VALUES (1,'ink',x'00ff'),(2,'ink',NULL),(3,NULL,NULL)")
abort unless ShiftedQueries.fetch("List",2) == [[2, "ink"], [3, nil]]
abort unless ShiftedQueries.fetch("Top","ink") == ["ink",1]
abort unless ShiftedQueries.fetch("Top","' OR 1=1 --").nil?
abort unless ShiftedQueries.fetch("Note","\x00\xff".b) == ['#{abort}',"\x00\xff".b]
abort unless ShiftedQueries.fetch("Offset", 2, 1) == [2]
abort unless ShiftedQueries.fetch("Offset", 0, 0).nil?
# Evaluating abs on the last row raises integer overflow in SQLite.
db.execute("INSERT INTO trays VALUES (-9223372036854775808, NULL, NULL)")
abort unless ShiftedQueries.fetch("One") == [1]
begin
  ShiftedQueries.fetch("List")
  abort
rescue ArgumentError
end`)
	cmd.Dir = dir
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(data))
	}
}

func TestGoScopeArguments(t *testing.T) {
	dir := t.TempDir()
	modelFile(t, dir, "shelf.rb", `class Shelf < ActiveRecord::Base
 scope :ready, ->(bin) { where(bin: bin).where.not(blocked: bin) }
end`)
	report, err := Rails(dir)
	if err != nil {
		t.Fatal(err)
	}
	files, err := Generate("to-go", report, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "queries.go"), files["queries.go"], 0600); err != nil {
		t.Fatal(err)
	}
	sourceFile(t, dir, "queries_test.go", `package queries
import ("context";"testing")
func TestInvalid(t *testing.T){
    for _,params:=range []map[string]any{nil,{"other":3},{"bin":nil},{"bin":[]byte(nil)},{"bin":3,"x":4},{"bin":[]int{1}}} {
        if _,err:=Run(context.Background(),nil,"shelf_ready",params);err==nil{t.Fatal(params)}
    }
}`)
	cmd := exec.CommandContext(t.Context(), "go", "test", "queries.go", "queries_test.go")
	cmd.Dir = dir
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(data))
	}
}
