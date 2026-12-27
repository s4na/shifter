package queries

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func sourceFile(t *testing.T, root, name, source string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestGoConstantSelect(t *testing.T) {
	dir := t.TempDir()
	sourceFile(t, dir, "cols.go", `package store
const columns = "p.id, COALESCE(p.note, 'isn''t ?;')"
`)
	sourceFile(t, dir, "read.go", `package store
import "database/sql"
func Pages(db *sql.DB, start int) {
	db.QueryContext(ctx, "SELECT "+columns+" FROM pages p WHERE p.id>? ORDER BY p.id LIMIT ?", start, 12)
	db.QueryRow("SELECT COUNT(*) FROM pages WHERE folder IN (?,?)", start, start).Scan(&total)
	db.QueryRowContext(ctx, "SELECT n FROM pages WHERE label=?", canonical("private label"))
	db.Query("SELECT id FROM pages;")
}
`)
	sourceFile(t, dir, "read_test.go", "not Go")
	r, err := Go(dir)
	want := []Query{
		{"Pages", "read.go", 4, "SELECT p.id, COALESCE(p.note, 'isn''t ?;') FROM pages p WHERE p.id>? ORDER BY p.id LIMIT ?", []string{"start", "arg2"}, false},
		{"Pages_2", "read.go", 5, "SELECT COUNT(*) FROM pages WHERE folder IN (?,?)", []string{"start", "start_2"}, true},
		{"Pages_3", "read.go", 6, "SELECT n FROM pages WHERE label=?", []string{"arg1"}, true},
		{"Pages_4", "read.go", 7, "SELECT id FROM pages;", []string{}, false},
	}
	if err != nil || len(r.Issues) != 0 || !reflect.DeepEqual(r.Queries, want) {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestGoReportsUnknownQueries(t *testing.T) {
	dir := t.TempDir()
	sourceFile(t, dir, "read.go", `package store
func read(db Store, filter string){
//line FAKE:777
 db.Query("SELECT * FROM pages " + filter)
 db.QueryContext(ctx, "SELECT title FROM pages", more...)
 db.QueryRow("INSERT INTO pages VALUES (NULL) RETURNING id")
 db.Query("SELECT title FROM pages WHERE label=?", "private", extra)
 db.Query("SELECT 1; DELETE FROM pages")
 db.QueryRow("SELECT ?1", n)
 db.Query("SELECT id FROM pages WHERE id=@id", n)
 db.Query("SELECT unknown_function(?)", n)
 db.Query("SELECT \"unknown_function\"(?)", n)
 db.Query("SELECT * FROM pages -- hidden text")
 query:=db.Query
}
`)
	r, err := Go(dir)
	if err != nil || len(r.Queries) != 0 || len(r.Issues) != 11 {
		t.Fatalf("%v %+v", err, r)
	}
	for i, issue := range r.Issues {
		if issue.Line != i+4 || issue.File != "read.go" || issue.Reason == "" {
			t.Fatal(issue)
		}
	}
	if strings.Contains(fmt.Sprint(r.Issues), "private") {
		t.Fatal("literal copied into diagnostics")
	}
}

func TestGoQueryRejectsSymlink(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	sourceFile(t, other, "read.go", "package store")
	if err := os.Symlink(filepath.Join(other, "read.go"), filepath.Join(dir, "read.go")); err != nil {
		t.Fatal(err)
	}
	if _, err := Go(dir); err == nil {
		t.Fatal("accepted a symlink")
	}
}
