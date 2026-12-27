package gohandler_test

import (
	"go/ast"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/routes/gohandler"
	"github.com/s4na/shifter/internal/routes/registration"
)

func TestExtraArgumentRequiresTheOriginalParameterAndType(t *testing.T) {
	const src = `package web
import("net/http"; ext "example.invalid/first"; other "example.invalid/second")
type actor struct{ active bool }
func wrap(next func(http.ResponseWriter,*http.Request,ACTOR))http.HandlerFunc {
 return func(w http.ResponseWriter,r *http.Request) { next(w,r,ACTOR{}) }
}
func test(w http.ResponseWriter, a TYPE) bool { return true }
func show(w http.ResponseWriter,r *http.Request, user ACTOR) {
 EDIT
 if !test(w,user) { return }
}
func mount(m *http.ServeMux){m.HandleFunc("GET /draft",wrap(show))}
`
	for _, tc := range []struct {
		typ, decl, edit string
		match           bool
	}{
		{"actor", "actor", "", true},
		{"ext.Actor", "ext.Actor", "", true},
		{"ext.Actor", "ext.Other", "", false},
		{"ext.Actor", "other.Actor", "", false},
		{"ext.Actor", "actor", "", false},
		{"actor", "actor", "user=actor{}", false},
		{"actor", "actor", "_=&user", false},
		{"actor", "actor", "user.active=true", false},
		{"actor", "actor", "change(user)", false},
	} {
		root := t.TempDir()
		s := strings.NewReplacer("ACTOR", tc.typ, "TYPE", tc.decl, "EDIT", tc.edit).Replace(src)
		if err := os.WriteFile(filepath.Join(root, "web.go"), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
		pkg, err := gohandler.Read(root)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		pkg.Registrations.Walk(func(site registration.Site) {
			h, wrapped := pkg.Resolve(site.Handler)
			if !wrapped || h.Extra == nil {
				t.Fatal(tc)
			}
			ast.Inspect(h.Body, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok && pkg.Function(call.Fun) != nil {
					fn := pkg.Function(call.Fun)
					if pkg.ExtraArgument(h, call.Args[1], fn.Type.Params.List[1].Type) != tc.match {
						t.Fatal(tc)
					}
					found = true
				}
				return true
			})
		}, func(ast.Node, string) { t.Fatal("unsupported registration") })
		if !found {
			t.Fatal("missing call", tc)
		}
	}
}
