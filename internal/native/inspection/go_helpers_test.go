package inspection

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/native"
)

func TestAuditLinkedHelper(t *testing.T) {
	root := input(t, map[string]string{
		"go.mod": "module tools.example/kit\ngo 1.22\n",
		"server/routes.go": `package api
import ("net/http"; "tools.example/kit/filter")
func routes() http.Handler {
 m:=http.NewServeMux()
 m.HandleFunc("GET /light",pick)
 m.HandleFunc("POST /colors",mix)
 m.HandleFunc("GET /dark",pick)
 return m
}
func pick(w http.ResponseWriter,r *http.Request){
 w.Write([]byte(filter.Tint("green")))
}
func mix(w http.ResponseWriter,r *http.Request){
 w.Write([]byte(filter.Blend("blue")))
}`,
		"filter/ops.go": `package filter
import "strings"
func Tint(s string)string{return strings.ToTitle(s)}
func Blend(s string)string{return strings.ToUpper(s)}`,
	})
	in, err := native.Open("to-rails", root, false, "server")
	if err != nil {
		t.Fatal(err)
	}
	if files, err := in.Generate(); err == nil || files != nil {
		t.Fatal("generated a server with unsupported helper")
	}
	var previous string
	for i := 0; i < 2; i++ {
		r, err := InspectInput(in)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(r)
		if err != nil || strings.Contains(string(data), "filter") || strings.Contains(string(data), "Tint") || i > 0 && previous != string(data) {
			t.Fatal("inconsistent or identifying report")
		}
		previous = string(data)
		if r.Result != "blocked" || r.HelpersChecked != 2 || r.MethodsChecked != 2 || !slices.Equal(r.Blocked, []int{1, 3}) || !slices.Equal(r.Pending, []int{2}) || r.DependencyIssues != 0 {
			t.Fatalf("lost linked failure: %+v", r)
		}
		count := 0
		for _, p := range r.Problems {
			if p.Stage == "method" {
				count++
				if p.File != 1 || p.Line != 11 || p.Reason != "unsupported local helper" || !slices.Equal(p.Routes, []int{1, 3}) {
					t.Fatalf("wrong parent location: %+v", p)
				}
			}
		}
		if count != 1 {
			t.Fatal("missing shared helper issue")
		}
	}
}

func TestLinkedTypeLocation(t *testing.T) {
	root := input(t, map[string]string{
		"go.mod": "module tools.example/kit\ngo 1.22\n",
		"entry/routes.go": `package entry
import ("net/http"; "tools.example/kit/tool")
func routes() http.Handler{
 m:=http.NewServeMux()
 m.HandleFunc("GET /art",serve)
 return m
}
func serve(w http.ResponseWriter,r *http.Request){
 _ = tool.Big()
 w.WriteHeader(204)
}`,
		"tool/values.go": `package tool
func Big() [4097]byte{return [4097]byte{}}`,
	})
	in, err := native.Open("to-rails", root, false, "entry")
	if err != nil {
		t.Fatal(err)
	}
	r, err := InspectInput(in)
	if err != nil || r.HelpersChecked != 1 || !slices.Equal(r.Blocked, []int{1}) {
		t.Fatal("missed bad helper type", r, err)
	}
	count := 0
	for _, p := range r.Problems {
		if p.Stage == "method" {
			count++
			if p.File != 1 || p.Line != 9 || p.Reason != "unsupported local helper" {
				t.Fatalf("reported a dependency position: %+v", p)
			}
		}
	}
	if count != 1 {
		t.Fatal("duplicate or missing call site")
	}
}

func TestLocalAdapterCannotReplaceHelper(t *testing.T) {
	root := input(t, map[string]string{
		"go.mod": "module github.com/distribution/reference\ngo 1.22\n",
		"entry/routes.go": `package entry
import ("net/http"; local "github.com/distribution/reference")
func routes() http.Handler{
 m:=http.NewServeMux()
 m.HandleFunc("GET /sample",serve)
 return m
}
func serve(w http.ResponseWriter,r *http.Request){
 if _,err:=local.ParseNormalizedNamed("box");err!=nil{w.WriteHeader(409)}
}`,
		"key.go": `package reference
import "errors"
func failure()error{return errors.New("unknown")}
func ParseNormalizedNamed(string)(string,error){return "",failure()}`,
	})
	in, err := native.Open("to-rails", root, false, "entry")
	if err != nil {
		t.Fatal(err)
	}
	if files, err := in.Generate(); err == nil || files != nil {
		t.Fatal("used an adapter for a local import")
	}
}
