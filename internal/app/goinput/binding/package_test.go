package binding_test

import (
	"go/ast"
	"os"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/app/goinput/binding"
	"github.com/s4na/shifter/internal/routes"
)

func TestLookupBindsTheSelectedReceiverAndWriter(t *testing.T) {
	root := t.TempDir()
	code := `package sample
import web "net/http"
type A struct{}
type B struct{}
func (a A) handle(w web.ResponseWriter,r *web.Request){w.WriteHeader(201)}
func (b B) handle(w web.ResponseWriter,r *web.Request){w.WriteHeader(403)}
func (b B) register(){web.HandleFunc("GET /path", b.handle)}
func (a A) install(){web.HandleFunc("GET /restricted", guard(a.handle))}`
	if err := os.WriteFile(filepath.Join(root, "sample.go"), []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	pkg, err := binding.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	h, reason := pkg.Lookup(routes.Route{File: "sample.go", Line: 7, Path: "/path", Method: "GET"})
	if reason != "" {
		t.Fatal(reason)
	}
	call := binding.Statement(h.Body.List[0], 1)
	if !pkg.Method(call, h.Writer, "WriteHeader") || pkg.Method(call, h.Request, "WriteHeader") || call.Args[0].(*ast.BasicLit).Value != "403" {
		t.Fatal(call)
	}
	for _, route := range []routes.Route{
		{File: "sample.go", Line: 7, Path: "/path", Method: "POST"},
		{File: "sample.go", Line: 8, Path: "/restricted", Method: "GET"},
	} {
		if _, reason := pkg.Lookup(route); reason == "" {
			t.Fatal("accepted ambiguous or wrapped handler")
		}
	}
}
