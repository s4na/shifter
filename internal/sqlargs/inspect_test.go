package sqlargs

import (
	"go/ast"
	"os"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/source"
)

func TestMutationUsesLexicalIdentity(t *testing.T) {
	for _, tc := range []struct {
		edit    string
		changed bool
	}{
		{"id++", true},
		{"for _, id = range []int{2} {}", true},
		{"_ = &id", true},
		{"if id:=4;id>2{id++}", false},
		{"for _,id:=range []int{2}{id++}", false},
	} {
		root := t.TempDir()
		data := []byte("package p; func id()int{return 1}; func run(){id:=id();" + tc.edit + ";_=id}")
		if err := os.WriteFile(filepath.Join(root, "p.go"), data, 0600); err != nil {
			t.Fatal(err)
		}
		pkg, err := source.InspectGo(root)
		if err != nil {
			t.Fatal(err)
		}
		f := index(pkg)
		found := false
		for obj, c := range f.assigned {
			if ast.Unparen(c.Fun).(*ast.Ident).Name != "id" {
				continue
			}
			found = true
			if f.changed[obj] != tc.changed {
				t.Fatal(tc)
			}
		}
		if !found {
			t.Fatal("missing local")
		}
	}
}
