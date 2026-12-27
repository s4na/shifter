package reply_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/app/goinput/binding"
	"github.com/s4na/shifter/internal/app/goinput/reply"
	"github.com/s4na/shifter/internal/routes"
)

func TestConstantAndDynamicReplies(t *testing.T) {
	root := t.TempDir()
	src := `package sample
import("net/http";"encoding/json")
func setup(){
 http.HandleFunc("GET /value",func(w http.ResponseWriter,r *http.Request){json.NewEncoder(w).Encode(false)})
 http.HandleFunc("GET /dynamic",func(w http.ResponseWriter,r *http.Request){json.NewEncoder(w).Encode(r.Method)})
}`
	if err := os.WriteFile(filepath.Join(root, "sample.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	pkg, err := binding.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for i, path := range []string{"/value", "/dynamic"} {
		h, reason := pkg.Lookup(routes.Route{Method: "GET", Path: path, File: "sample.go", Line: 4 + i})
		if reason != "" {
			t.Fatal(reason)
		}
		ep := reply.Standalone(pkg, h)
		if i == 0 && (ep == nil || ep.Body != false || ep.Status != 200) || i == 1 && ep != nil {
			t.Fatal(path, ep)
		}
	}
}
