package app

import "testing"

func TestLocalHandlerRoundTrip(t *testing.T) {
	const source = `package main
import ("encoding/json"; "net/http"; "io")
func router() http.Handler {
 m:=http.NewServeMux()
 note:=func(w http.ResponseWriter,_ *http.Request){io.WriteString(w,"ready")}
 m.HandleFunc("GET /note",note)
 data:=func(w http.ResponseWriter,_ *http.Request){
  w.Header().Set("Content-Type","application/json")
  json.NewEncoder(w).Encode(map[string]any{"rate":7})
 }
 stop:=func(w http.ResponseWriter,_ *http.Request){w.WriteHeader(204)}
 m.HandleFunc("GET /note/{id}",note)
 m.HandleFunc("GET /rate",data)
 m.HandleFunc("POST /stop",stop)
 return m
}`
	// Adapt the original router only in its test harness. The source
	// package does not depend on the generated server's constructor.
	const probe = `package main
import "net/http"
func Handler(any) (http.Handler,error) {return router(),nil}
`
	root := serverFixture(t, map[string][]byte{
		"app.go":          []byte(source),
		"adapter_test.go": []byte(probe),
		"go.mod":          []byte("module example.invalid/local\n\ngo 1.26\n"),
	})
	convert := func(dir, direction string) string {
		t.Helper()
		p, err := Inspect(direction, dir)
		if err != nil || len(p.Endpoints) != 4 || len(p.Issues) != 0 {
			t.Fatal(p, err)
		}
		files, err := Generate(direction, p, false)
		if err != nil {
			t.Fatal(err)
		}
		return serverFixture(t, files)
	}
	rails := convert(root, "to-rails")
	back := convert(rails, "to-go")
	inputs := [][3]string{
		{"GET", "/note", ""}, {"GET", "/note/7", ""}, {"GET", "/rate", ""}, {"POST", "/stop", ""},
	}
	before := frameworkResponses(t, root, inputs, true)
	middle := frameworkResponses(t, rails, inputs, false)
	after := frameworkResponses(t, back, inputs, true)
	if before[0].Body != "ready" || before[1].Body != "ready" || before[2].Body != "{\"rate\":7}\n" || before[3].Status != 204 {
		t.Fatal(before)
	}
	for i, in := range inputs {
		if before[i] != middle[i] || before[i] != after[i] {
			t.Errorf("%v: Go %v, Rails %v, restored %v", in, before[i], middle[i], after[i])
		}
	}
}
