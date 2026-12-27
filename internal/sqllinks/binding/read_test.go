package binding_test

import (
	"go/ast"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/source"
	"github.com/s4na/shifter/internal/sqllinks/binding"
)

const sample = `package data
import (
	"context"
	"database/sql"
)
type Adapter struct{ *sql.DB }
type Table struct{ conn *sql.DB }
func (t *Table) Read(ctx context.Context, id int64, key string) (string, error) {
	var value string
	err := t.conn.QueryRowContext(ctx, "SELECT value FROM samples WHERE tag = ? AND id = ?", key, id).Scan(&value)
	return value, err
}
`

func inspect(t *testing.T, src string) (*binding.Index, *ast.FuncDecl, *ast.CallExpr) {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "db.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	pkg, err := source.InspectGo(root)
	if err != nil {
		t.Fatal(err)
	}
	var fn *ast.FuncDecl
	var query *ast.CallExpr
	ast.Inspect(pkg.Files[0], func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.FuncDecl:
			fn = v
		case *ast.CallExpr:
			if sel, ok := v.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "QueryRowContext" {
				query = v
			}
		}
		return true
	})
	if fn == nil || query == nil {
		t.Fatal("fixture must declare a query method")
	}
	return binding.New(pkg), fn, query
}

func TestReceiverAndSQLOrder(t *testing.T) {
	for _, tc := range []struct {
		field         string
		custom, known bool
	}{
		{"*sql.DB", false, true}, {"*Adapter", true, true}, {"*Other", true, false},
	} {
		d, fn, c := inspect(t, strings.Replace(sample, "conn *sql.DB", "conn "+tc.field, 1))
		custom, known := d.Receiver(fn, c)
		if known != tc.known || (known && custom != tc.custom) {
			t.Fatal(tc, custom, known)
		}
		if name, ok := d.Scalar(fn, c); !ok || name != "string" {
			t.Fatal(name, ok)
		}
		if args, ok := d.BindTypes(fn, c, 3); !ok || !slices.Equal(args, []string{"string", "int64"}) {
			t.Fatal(args, ok)
		}
		if _, ok := d.BindTypes(fn, c, 2); ok {
			t.Fatal("accepted wrong argument count")
		}
	}
}

func TestScalarAndParametersMustMatchDeclarations(t *testing.T) {
	for _, change := range []struct {
		before, after string
		scalar, bind  bool
	}{
		{"return value, err", `return "", err`, false, true},
		{"return value, err", "return value, nil", false, true},
		{"Scan(&value)", "Scan(&key)", false, true},
		{"key, id).Scan", "key, key).Scan", true, false},
		{"ctx context.Context", "ctx other.Context", true, false},
		{"id int64", "id int", true, false},
		{"func (t *Table)", "type string int\nfunc (t *Table)", false, false},
	} {
		d, fn, c := inspect(t, strings.Replace(sample, change.before, change.after, 1))
		_, scalar := d.Scalar(fn, c)
		_, bind := d.BindTypes(fn, c, 3)
		if scalar != change.scalar || bind != change.bind {
			t.Fatal(change, scalar, bind)
		}
	}
}

func TestUnimplementedDeclarationDoesNotReturnAScalar(t *testing.T) {
	d, fn, c := inspect(t, sample)
	fn.Body = nil
	if _, ok := d.Scalar(fn, c); ok {
		t.Fatal("missing body")
	}
}
