package app

import (
	"strings"
	"testing"
)

const numberFixture = `package main
import ("encoding/json"; "net/http"; "strconv")
func routes()http.Handler{
 mux:=http.NewServeMux()
 mux.HandleFunc("GET /meter/{count}",meter)
 mux.HandleFunc("GET /flag/{count}",flag)
 return mux
}
func score(v int64)int64{return (v-2)*9}
func meter(w http.ResponseWriter,r *http.Request){
 n,e:=strconv.ParseInt(r.PathValue("count"),10,8)
 if e!=nil {http.Error(w,"bad input",422);return}
 w.Header().Set("Content-Type","application/json")
 json.NewEncoder(w).Encode(map[string]any{"score":score(n),"high":n>=12})
}
func flag(w http.ResponseWriter,r *http.Request){
 n,e:=strconv.ParseInt(r.PathValue("count"),10,64)
 if e!=nil {w.WriteHeader(400);return}
 json.NewEncoder(w).Encode(map[string]bool{"above":n+1 > 0})
}`

func TestArithmeticRoundTrip(t *testing.T) {
	root := serverFixture(t, map[string][]byte{
		"main.go":         []byte(numberFixture),
		"adapter_test.go": []byte("package main\nimport \"net/http\"\nfunc Handler(any)(http.Handler,error){return routes(),nil}"),
		"go.mod":          []byte("module example.invalid/meters\n\ngo 1.26\n"),
	})
	convert := func(direction, dir string) string {
		t.Helper()
		plan, err := Inspect(direction, dir)
		if err != nil || len(plan.Endpoints) != 2 || len(plan.Issues) != 0 {
			t.Fatal(plan, err)
		}
		files, err := Generate(direction, plan, false)
		if err != nil {
			t.Fatal(err)
		}
		return serverFixture(t, files)
	}
	middle := convert("to-rails", root)
	restored := convert("to-go", middle)
	var inputs [][3]string
	for _, path := range []string{"/meter/11", "/meter/12", "/meter/+012", "/meter/-128", "/meter/127", "/meter/128", "/meter/-129", "/meter/abc", "/meter/1_0", "/flag/0", "/flag/9223372036854775807", "/flag/-9223372036854775808", "/flag/9223372036854775808"} {
		inputs = append(inputs, [3]string{"GET", path, ""})
	}
	original := frameworkResponses(t, root, inputs, true)
	rails := frameworkResponses(t, middle, inputs, false)
	again := frameworkResponses(t, restored, inputs, true)
	if original[1].Body != "{\"high\":true,\"score\":90}\n" || original[5].Status != 422 || original[10].Body != "{\"above\":false}\n" {
		t.Fatal(original)
	}
	for i, in := range inputs {
		if original[i] != rails[i] || original[i] != again[i] {
			t.Errorf("%v: Go %v Rails %v restored %v", in, original[i], rails[i], again[i])
		}
	}
}

func TestRejectUnsafeCalculation(t *testing.T) {
	for _, edit := range [][2]string{
		{"return (v-2)*9", "println(v);return (v-2)*9"},
		{"return (v-2)*9", "return v/2"},
		{"score(n)", "score(n+1)"},
		{"10,8", "16,8"},
		{"10,8", "10,7"},
		{"422);return", "422)"},
		{"w.Header()", "observe(n);w.Header()"},
		{"n>=12", "n>=threshold()"},
		{"r.PathValue(\"count\")", "r.PathValue(\"unused\")"},
	} {
		src := strings.Replace(numberFixture, edit[0], edit[1], 1)
		root := serverFixture(t, map[string][]byte{"main.go": []byte(src)})
		plan, err := Inspect("to-rails", root)
		if err != nil || len(plan.Endpoints) != 1 || plan.Endpoints[0].Route.Path != "/flag/:count" || len(plan.Issues) == 0 {
			t.Errorf("change %v: %v %v", edit, plan, err)
		}
	}
}
