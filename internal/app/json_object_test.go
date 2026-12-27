package app

import "testing"

func TestGoJSONObjectRoundTrip(t *testing.T) {
	const source = `package main
import ("encoding/json"; "net/http"; clock "time")
func router() http.Handler {
    mux := http.NewServeMux()
    mux.HandleFunc("GET /sample", func(w http.ResponseWriter, r *http.Request){
        w.Header().Set("Content-Type","application/json; charset=utf-8")
        w.WriteHeader(http.StatusAccepted)
        json.NewEncoder(w).Encode(struct {
            Value string ` + "`json:\"value\"`" + `
            When string ` + "`json:\"created_at\"`" + `
            Count int64
            Active bool
        }{"#{2+2} <&>", clock.Now().UTC().Format(clock.RFC3339), 9223372036854775807, true})
    })
    mux.HandleFunc("GET /fixed", func(w http.ResponseWriter, r *http.Request){
        json.NewEncoder(w).Encode(struct { Z string; A int }{A: -3, Z: "safe"})
    })
    return mux
}`
	const probe = `package main
import "net/http"
func Handler(any) (http.Handler,error) {return router(),nil}
`
	root := serverFixture(t, map[string][]byte{"app.go": []byte(source), "adapter_test.go": []byte(probe), "go.mod": []byte("module example.invalid/objects\n\ngo 1.26\n")})
	convert := func(dir, direction string) string {
		t.Helper()
		p, err := Inspect(direction, dir)
		if err != nil || len(p.Endpoints) != 2 || len(p.Issues) != 0 {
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
	inputs := [][3]string{{"GET", "/sample", ""}, {"GET", "/fixed", ""}}
	before := frameworkResponses(t, root, inputs, true)
	middle := frameworkResponses(t, rails, inputs, false)
	after := frameworkResponses(t, back, inputs, true)
	if before[0].Status != 202 || before[0].Body != `{"value":"#{2+2} \u003c\u0026\u003e","created_at":"2000-01-01T00:00:00Z","Count":9223372036854775807,"Active":true}`+"\n" || before[1].Body != `{"Z":"safe","A":-3}`+"\n" {
		t.Fatal(before)
	}
	for i, in := range inputs {
		if before[i] != middle[i] || before[i] != after[i] {
			t.Errorf("%v: Go %v, Rails %v, restored %v", in, before[i], middle[i], after[i])
		}
	}
}
