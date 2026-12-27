package control_test

import (
	"go/ast"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/flows/control"
	"github.com/s4na/shifter/internal/routes/gohandler"
)

const cursorTypes = `package sample
import "database/sql"
var db *sql.DB
type shelf struct{}
func (shelf) Query(string) (*pages,error){return nil,nil}
type pages struct{}
func (*pages) Next() bool{return false}
var local shelf
var global *pages
`

func inspectCursor(t *testing.T, source string) (control.Plan, bool) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "list.go"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := gohandler.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, decl := range p.Files[0].Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == "list" {
			return control.Inspect(p, gohandler.Handler{Body: fn.Body})
		}
	}
	t.Fatal("missing fixture handler")
	return nil, false
}

func TestCursorConditions(t *testing.T) {
	for _, tc := range []struct {
		body  string
		count int
	}{
		{`rows,err:=local.Query("books");if err!=nil{return}
		  for rows.Next(){consume()}`, 1},
		{`var err error
		  rows,err:=db.QueryContext(ctx,stmt,params...)
		  if err!=nil{return}
		  defer rows.Close()
		  for (rows.Next()){var title string;if err:=rows.Scan(&title);err!=nil{return}}
		  check(rows.Err())`, 1},
		{`if rows,err:=db.Query(stmt);err==nil{
		    for rows.Next(){
		      rows,_:=local.Query("pages")
		      for rows.Next(){consume()}
		    }
		  }`, 2},
	} {
		plan, ok := inspectCursor(t, cursorTypes+"func list(){"+tc.body+"}")
		if !ok || len(plan) != tc.count {
			t.Fatalf("%s: %v", tc.body, plan)
		}
		for stmt, op := range plan {
			if _, loop := stmt.(*ast.ForStmt); !loop || op.Kind != "cursor" || op.Cancel != nil || op.Lookup != nil {
				t.Fatalf("unexpected operation: %+v", op)
			}
		}
	}
}

func TestRejectAmbiguousCursorOrUnsupportedBody(t *testing.T) {
	const base = cursorTypes + `func list(){
 rows,err:=local.Query("books")
 if err!=nil{return}
 for rows.Next(){consume()}
}`
	for _, change := range [][2]string{
		{"local.Query", "local.QueryRow"},
		{"local.Query", "local.Other"},
		{"local.Query(", "shelf.Query(local,"},
		{"rows,err:=", "rows,rows:="},
		{"rows,err:=local.Query", "err,rows:=local.Query"},
		{"rows,err:=", "var rows *pages;var err error;rows,err="},
		{"rows,err:=", "rows,err:=global, nil; _,_="},
		{"rows.Next()", "global.Next()"},
		{"rows.Next()", "other.rows.Next()"},
		{"rows.Next()", "read().Next()"},
		{"rows.Next()", "rows.Next(1)"},
		{"rows.Next()", "rows.Next() && check()"},
		{"rows.Next()", "!rows.Next()"},
		{"rows.Next()", ""},
		{"rows.Next()", "start();rows.Next();"},
		{"rows.Next()", ";rows.Next();step()"},
		{"consume()", ""},
		{"consume()", "rows=global"},
		{"consume()", "*rows=*global"},
		{"consume()", "change(&rows)"},
		{"consume()", "alias:=rows;use(alias)"},
		{"consume()", "check(rows.Next())"},
		{"consume()", "if check(){break}"},
		{"consume()", "if check(){continue}"},
		{"consume()", "use(func(){})"},
		{"consume()", "go work()"},
		{"consume()", "ch<-value"},
		{"consume()", "count++"},
		{"consume()", "switch mode{}"},
		{"consume()", "for check(){consume()}"},
		{"consume()", "defer unknown()"},
		{"Next() bool{return false}", "Next() int{return 0}"},
		{"Next() bool", "Next(skip ...bool) bool"},
		{"type pages struct{}\nfunc (*pages) Next() bool{return false}", "type pages struct{ Next func() bool }"},
	} {
		src := strings.Replace(base, change[0], change[1], 1)
		if _, ok := inspectCursor(t, src); ok || src == base {
			t.Fatalf("accepted %q", change)
		}
	}
}
