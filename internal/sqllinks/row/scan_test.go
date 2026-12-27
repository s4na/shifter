package row_test

import (
	"go/ast"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/source"
	"github.com/s4na/shifter/internal/sqllinks/row"
)

const direct = `package data
import "database/sql"
type Item struct{ID int64; Label string; Optional *int64}
func fetch(db *sql.DB)(Item,error){
 var item Item
 err:=db.QueryRow("SELECT id,label,extra FROM goods").Scan(&item.ID,&item.Label,decode{&item.Optional})
 return item,err
}`

func inspect(t *testing.T, src string) *row.Layout {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "db.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	pkg, err := source.InspectGo(root)
	if err != nil {
		t.Fatal(err)
	}
	fn := pkg.Files[0].Decls[2].(*ast.FuncDecl)
	var query *ast.CallExpr
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "QueryRow" {
				query = c
			}
		}
		return true
	})
	if query == nil {
		t.Fatal("no query")
	}
	return row.Inspect(pkg, fn, query)
}

func TestDirectColumnsKeepUnknownPositions(t *testing.T) {
	r := inspect(t, direct)
	if r == nil || len(r.Columns) != 3 || r.Columns[0].Field != "ID" || r.Columns[1].Field != "Label" || r.Columns[2].Field != "" || r.Columns[2].Position != 3 || r.Helper != "" {
		t.Fatal(r)
	}
	for _, replacement := range []string{"return other,err", "return item,nil", "audit();return item,err"} {
		if v := inspect(t, strings.Replace(direct, "return item,err", replacement, 1)); v != nil {
			t.Fatal(replacement, v)
		}
	}
}

func TestHelperMustScanThisRowAndReturnItsError(t *testing.T) {
	const helper = `package data
import "database/sql"
type Item struct{ Title string }
func fetch(db *sql.DB)(Item,error){return scan(db.QueryRow("SELECT title FROM goods"))}
func scan(r *sql.Row)(value Item,err error){
 err=r.Scan(&value.Title)
 return
}`
	r := inspect(t, helper)
	if r == nil || r.Helper != "db.go:5:1" || r.Scan != "db.go:6:6" || len(r.Columns) != 1 || r.Columns[0].Field != "Title" {
		t.Fatal(r)
	}
	for _, replacement := range []string{"other.Scan(&value.Title)", "r.Scan(&other.Title)", "r.Scan(&value.Title); audit()"} {
		if v := inspect(t, strings.Replace(helper, "r.Scan(&value.Title)", replacement, 1)); v != nil {
			t.Fatal(replacement, v)
		}
	}
}

func TestFieldsNeedAnUnmodifiedLocalAndOneScanPosition(t *testing.T) {
	const page = `package web
type Item struct{ Title string; ID int }
func page(){
 v,err:=read()
 if err!=nil{return}
 publish(v.Title,v.ID)
}`
	layout := &row.Layout{Columns: []row.Column{{Position: 1, Field: "ID"}, {Position: 2, Field: "Title"}, {Position: 3, Field: "Title"}}}
	for _, prefix := range []string{"", "v.ID++;", "v=another();", "take(&v);"} {
		dir := t.TempDir()
		data := strings.Replace(page, "publish(", prefix+"publish(", 1)
		if err := os.WriteFile(filepath.Join(dir, "page.go"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		pkg, err := source.InspectGo(dir)
		if err != nil {
			t.Fatal(err)
		}
		body := pkg.Files[0].Decls[1].(*ast.FuncDecl).Body
		out := row.References(pkg, body, body.List[0].(*ast.AssignStmt), nil, layout)
		if prefix != "" {
			if out != nil {
				t.Fatal(prefix, out)
			}
			continue
		}
		if out == nil || len(out.Uses) != 2 || out.Uses[0].Column != 0 || out.Uses[1].Column != 1 {
			t.Fatal(out)
		}
	}
}

func TestRecordDestinationsCheckAddressesAndColumnTypes(t *testing.T) {
	const custom = "decode{&item.Optional}"
	for _, input := range []string{direct, strings.Replace(direct, custom, "decode{To:&item.Optional}", 1)} {
		layout := inspect(t, input)
		if layout == nil || len(layout.Destinations) != 3 {
			t.Fatal(layout)
		}
		for i, d := range []row.Destination{
			{Position: 1, Field: "ID", Kind: "int64"},
			{Position: 2, Field: "Label", Kind: "string"},
			{Position: 3, Field: "Optional", Kind: "custom"},
		} {
			if layout.Destinations[i] != d {
				t.Fatal(layout.Destinations)
			}
		}
	}
	for _, replacement := range []string{
		"&item.ID",
		"&item.Optional",
		"decode{&other.Optional}",
		"decode{&item.Optional,run()}",
		"decode{other()}",
		"decode{&item.Label}",
		"convert(&item.Optional)",
	} {
		if layout := inspect(t, strings.Replace(direct, custom, replacement, 1)); layout == nil || len(layout.Destinations) != 0 {
			t.Fatal(replacement, layout)
		}
	}
}
