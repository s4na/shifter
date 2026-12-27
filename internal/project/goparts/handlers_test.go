package goparts_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/app"
	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/project/goparts"
	"github.com/s4na/shifter/internal/routes/discovery"
)

func TestPlansOnlyForMissingEndpoints(t *testing.T) {
	const src = `package web
import "net/http"
func register(){
 http.HandleFunc("POST /switch",serve)
 http.HandleFunc("PUT /switch",serve)
}
func serve(w http.ResponseWriter,r *http.Request){
 if r.Method=="PUT"{w.WriteHeader(202);return}
 w.WriteHeader(204)
}`
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "web.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := discovery.Go(root)
	if err != nil || len(r.Routes) != 2 {
		t.Fatal(err, r)
	}
	p := app.Plan{Routes: r.Routes}
	for n := 0; n <= 2; n++ {
		parts, err := goparts.Handlers(root, p, "", nil)
		if err != nil || parts["responses"].Count != 2 || parts["flows"].Count != 2-n {
			t.Fatal(n, parts, err)
		}
		_, hasFlow := parts["flows"]
		if hasFlow != (n < 2) {
			t.Fatal("unexpected control flow layer")
		}
		if n < 2 {
			p.Endpoints = append(p.Endpoints, endpoint.Spec{Route: r.Routes[n]})
		}
	}
}
