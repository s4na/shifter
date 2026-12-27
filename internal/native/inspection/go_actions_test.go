package inspection

import (
	"slices"
	"testing"
)

func TestAuditGoSharedDeclaration(t *testing.T) {
	root := input(t, map[string]string{
		"z.go": `package sample
import "net/http"

func init(){ panic("spindle") }
func read(w http.ResponseWriter,r *http.Request) { w.WriteHeader(204) }
func register(pattern string) { http.HandleFunc(pattern, spindle) }
func setup() {
 register("GET /sun")
 http.HandleFunc("GET /rain", read)
 register("POST /sun")
 http.HandleFunc("GET /fog", func(w http.ResponseWriter,r *http.Request){go read(w,r)})
 http.HandleFunc("GET /wind", unknown(read))
}`,
		"a.go": `package sample
import "net/http"
//line spindle.go:910
func spindle(w http.ResponseWriter,r *http.Request) {
 go w.WriteHeader(200)
}`,
	})
	r, first := blocked(t, "to-rails", root, "initialization", "factory")
	if r.Routes != 5 || r.MethodsChecked != 3 || !slices.Equal(r.Blocked, []int{1, 3, 4}) || !slices.Equal(r.Pending, []int{2, 5}) || r.Unchecked["actions"] != 2 {
		t.Fatalf("incorrect declaration coverage: %+v", r)
	}
	var methods []Problem
	for _, p := range r.Problems {
		if p.Stage == "method" {
			methods = append(methods, p)
		}
	}
	if len(methods) != 2 || methods[0].File != 1 || methods[0].Line != 5 || methods[0].Column != 2 || methods[0].Reason != "unsupported statement" || !slices.Equal(methods[0].Routes, []int{1, 3}) || !slices.Equal(methods[1].Routes, []int{4}) {
		t.Fatalf("incorrect method locations: %+v", methods)
	}
	if _, again := inspect(t, "to-rails", root); again != first {
		t.Fatal("unstable Go diagnostics")
	}
}

func TestAuditGoSharedTypeAndWrapper(t *testing.T) {
	root := input(t, map[string]string{"app.go": `package sample
import "net/http"
type Site struct { Value chan string }
func (s *Site) one(w http.ResponseWriter, r *http.Request){ w.WriteHeader(201) }
func (s *Site) two(w http.ResponseWriter, r *http.Request){ w.WriteHeader(202) }
func wrap(fn http.HandlerFunc) http.HandlerFunc { go observe(); return fn }
func routes(s *Site) {
 http.HandleFunc("GET /a",s.one)
 http.HandleFunc("GET /b",wrap(s.two))
}`})
	r, _ := blocked(t, "to-rails", root, "factory", "method")
	if !slices.Equal(r.Blocked, []int{1, 2}) || r.MethodsChecked != 3 || len(r.Pending) != 0 {
		t.Fatalf("missing method or wrapper: %+v", r)
	}
	var methods []Problem
	for _, p := range r.Problems {
		if p.Stage == "method" {
			methods = append(methods, p)
		}
	}
	if len(methods) != 2 || methods[0].Line != 3 || !slices.Equal(methods[0].Routes, []int{1, 2}) || methods[1].Line != 6 || !slices.Equal(methods[1].Routes, []int{2}) {
		t.Fatalf("expected one shared type error and a wrapper error: %+v", methods)
	}
}

func TestAuditGoUnresolvedIndex(t *testing.T) {
	root := input(t, map[string]string{"routes.go": goAPI + "\nfunc spindle() {}"})
	r, _ := blocked(t, "to-rails", root, "declaration")
	if len(r.Blocked) != 0 || r.MethodsChecked != 0 || !slices.Equal(r.Pending, []int{1}) {
		t.Fatal("unresolved index treated as verified")
	}
}
