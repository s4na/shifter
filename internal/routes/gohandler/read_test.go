package gohandler_test

import (
	"go/ast"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/s4na/shifter/internal/routes/gohandler"
	"github.com/s4na/shifter/internal/routes/registration"
)

func TestResolveWrappedAndDirectRegistrations(t *testing.T) {
	const src = `package web
import web "net/http"
type server struct{}
func (s server) gate(f web.HandlerFunc) web.HandlerFunc { return f }
func (s server) status(w web.ResponseWriter,r *web.Request) {w.WriteHeader(204)}
func setup(m *web.ServeMux, s server) {
	m.HandleFunc("GET /wrapped", s.gate(s.status))
	m.Handle("GET /direct", web.HandlerFunc(s.status))
	m.HandleFunc("GET /remote", elsewhere(s.status))
}`
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "web.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	pkg, err := gohandler.Read(root)
	if err != nil {
		t.Fatal(err)
	}
	// Project consumers must see identical sites and objects on each walk.
	var body *ast.BlockStmt
	for range 2 {
		var targets []string
		pkg.Registrations.Walk(func(site registration.Site) {
			targets = append(targets, registration.Target(pkg.Pos, site.Handler))
			h, wrapped := pkg.Resolve(site.Handler)
			if site.Pattern == "GET /remote" {
				if h.Body != nil {
					t.Fatal("resolved a wrapper from another package")
				}
				return
			}
			if wrapped != (site.Pattern == "GET /wrapped") || h.Writer == nil || h.Request == nil || h.Body == nil {
				t.Fatal("lost handler parameters or wrapper")
			}
			if body != nil && body != h.Body {
				t.Fatal("different handler body")
			}
			body = h.Body
		}, func(_ ast.Node, reason string) { t.Fatal(reason) })
		if !slices.Equal(targets, []string{"s.gate(s.status)", "web.HandlerFunc(s.status)", "elsewhere(s.status)"}) {
			t.Fatal(targets)
		}
	}
}
