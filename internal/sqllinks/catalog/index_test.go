package catalog_test

import (
	"go/ast"
	"os"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/layers/plan"
	"github.com/s4na/shifter/internal/mutations"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/source"
	"github.com/s4na/shifter/internal/sqllinks/catalog"
)

func TestOnlyAUniqueMatchingStatementSuppliesItsKey(t *testing.T) {
	if _, ok := catalog.New(nil); ok {
		t.Fatal("accepted missing reports")
	}
	const src = `package db
import "database/sql"
func get(db *sql.DB,id int64){
 db.QueryRow("SELECT name FROM goods WHERE id = ?",id)
}
`
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "web.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	pkg, err := source.InspectGo(root)
	if err != nil {
		t.Fatal(err)
	}
	var call *ast.CallExpr
	ast.Inspect(pkg.Files[0], func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			call = c
		}
		return true
	})
	q := queries.Query{Name: "get_2", File: "web.go", Line: 4, SQL: "SELECT name FROM goods WHERE id = ?", Args: []string{"id"}, Single: true}
	lookup := func(rows ...queries.Query) (catalog.Operation, bool) {
		t.Helper()
		index, ok := catalog.New(map[string]plan.Inspection{
			"queries":   {Report: queries.Report{Queries: rows}},
			"mutations": {Report: mutations.Report{}},
		})
		if !ok {
			t.Fatal("missing index")
		}
		return index.Find(pkg, call)
	}
	if got, ok := lookup(q); !ok || got.Name != "get_2" || got.Layer != "queries" || got.Mode != "one" || len(got.Args) != 1 || got.Call != call {
		t.Fatal(got, ok)
	}
	if _, ok := lookup(q, q); ok {
		t.Fatal("ambiguous location")
	}
	for _, change := range []func(*queries.Query){
		func(r *queries.Query) { r.Single = false },
		func(r *queries.Query) { r.File = "other.go" },
		func(r *queries.Query) { r.Line++ },
		func(r *queries.Query) { r.Args = nil },
		func(r *queries.Query) { r.SQL += " LIMIT 1" },
	} {
		other := q
		change(&other)
		if _, ok := lookup(other); ok {
			t.Fatal(other)
		}
	}
}
