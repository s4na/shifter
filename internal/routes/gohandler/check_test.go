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

func TestCheckRequiresTheHandlersReceiverAndRequest(t *testing.T) {
	const src = `package web
import "net/http"
type service struct{}
var other service
func (s *service) ok(w http.ResponseWriter,r *http.Request) bool { return false }
func (s *service) show(w http.ResponseWriter,r *http.Request){
 if err:=work();err!=nil{return}
 CALL
}
func setup(m *http.ServeMux, s *service){m.HandleFunc("GET /sample",s.show)}
`
	for _, tc := range []struct {
		call string
		want bool
	}{
		{"if !s.ok(w,r){return}", true},
		{"if !s.ok(w,r){return 1}", false},
		{"if !other.ok(w,r){return}", false},
		{"s=&other;if !s.ok(w,r){return}", false},
		{"r=&http.Request{};if !s.ok(w,r){return}", false},
		{"if !s.ok(w,r.Clone(ctx)){return}", false},
	} {

		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "web.go"), []byte(strings.Replace(src, "CALL", tc.call, 1)), 0600); err != nil {
			t.Fatal(err)
		}
		pkg, err := gohandler.Read(root)
		if err != nil {
			t.Fatal(err)
		}
		var seen bool
		pkg.Registrations.Walk(func(site registration.Site) {
			h, _ := pkg.Resolve(site.Handler)
			if h.Body == nil {
				t.Fatal("handler missing")
			}
			for _, s := range h.Body.List {
				if b, ok := s.(*ast.IfStmt); ok {
					fn, extra := pkg.EarlyReturn(h, b)
					if fn != nil {
						if fn.Name.Name != "ok" || extra.IsValid() {
							t.Fatal("unexpected check")
						}
						seen = true
					}
				}
			}
		}, func(ast.Node, string) { t.Fatal("unexpected registration") })
		if seen != tc.want {
			t.Fatal(tc)
		}
	}
}
