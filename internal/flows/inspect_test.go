package flows_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/responses"
	"github.com/s4na/shifter/internal/routes/gohandler"
	"github.com/s4na/shifter/internal/routes/discovery"
)

func scan(t *testing.T, src string) (flows.Report, responses.Report) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "web.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := discovery.Go(dir)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := gohandler.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	replies := responses.Inspect(pkg)
	return flows.Inspect(pkg, r.Routes, replies), replies
}

func one(body string) string {
	return `package web
import "net/http"
func setup(m *http.ServeMux){
	m.HandleFunc("GET /board",func(w http.ResponseWriter,r *http.Request){
` + body + `
	})
}`
}

func TestComparisonsUseOnlyImmediateAssignments(t *testing.T) {
	report, _ := scan(t, one(`
		err:=work()
		log("should not be copied")
		if err!=nil { panicReply(w);return }
		if ok:=allowed();!ok { http.NotFound(w,r);return }
		if value:=name();value=="hero" { render(w);return } else if r.Method=="HEAD" { trace() }
		if err:=second();nil!=err{ finish(w);return }
		finish(w)
`))
	if len(report.Flows) != 1 || len(report.Issues) != 0 {
		t.Fatal(report)
	}
	f := report.Flows[0]
	if len(f.Steps) != 6 || f.Steps[0].Op != "run" || f.Steps[1].Op != "predicate" {
		t.Fatal(f)
	}
	guard, text, check := f.Steps[2], f.Steps[3], f.Steps[4]
	if guard.Op != "bool" || !guard.Not || guard.Result != "ok" || guard.Then[0].Op != "reply" {
		t.Fatal(guard)
	}
	if text.Op != "text" || text.Value != "hero" || text.Else[0].Op != "method" || text.Else[0].Value != "HEAD" {
		t.Fatal(text)
	}
	if check.Op != "nil" || !check.Not || check.Result != "err" || f.Steps[5].Op != "finish" {
		t.Fatal(check)
	}
	data, err := json.Marshal(report)
	if err != nil || strings.Contains(string(data), "should not be copied") {
		t.Fatal("copied opaque source into the report")
	}
}

func TestUnsupportedControlOrNoReusableLogic(t *testing.T) {
	for name, body := range map[string]string{
		"straight":           `w.WriteHeader(204)`,
		"loop":               `for i:=0;i<1;i++{ if ok() { w.WriteHeader(204);return } }`,
		"defer":              `defer done();if ok(){w.WriteHeader(204);return}`,
		"goroutine":          `go done();if ok(){w.WriteHeader(204);return}`,
		"nested":             `if err:=work(func(){});err!=nil{w.WriteHeader(400);return}`,
		"switch":             `if ok(){switch code(){case 1:return}};w.WriteHeader(204)`,
		"replacement":        `w=other;if ok(){w.WriteHeader(204);return}`,
		"unrelated":          `if ok(){send(w)}else{deny(w)}`,
		"no current result":  `if ok:=check();allowed(){send(w)}else{deny(w)}`,
		"stale":              `ok:=access();log();if !ok{deny(w)}else{send(w)}`,
		"dead":               `if ok(){w.WriteHeader(204);return}; return; send(w)`,
		"shadowed request":   `r:=other;if r.Method=="POST"{send(w)}`,
		"rewritten method":   `r.Method="HEAD";if r.Method=="POST"{send(w)}`,
		"aliased method":     `change(&r.Method);if r.Method=="POST"{send(w)}`,
		"reassigned request": `r=other;if r.Method=="POST"{send(w)}`,
		"effect":             `if ok(){w.Header().Set("X-Sample","value");w.WriteHeader(204);return}`,
		"nesting":            strings.Repeat("if ok(){", 26) + `w.WriteHeader(204);return` + strings.Repeat("}", 26),
	} {
		t.Run(name, func(t *testing.T) {
			r, _ := scan(t, one(body))
			if len(r.Flows) != 0 || len(r.Issues) != 1 {
				t.Fatal(r)
			}
		})
	}
}

func TestDuplicateBindingsAndFinalReturn(t *testing.T) {
	r, _ := scan(t, `package web
import "net/http"
func setup(m *http.ServeMux){
	m.HandleFunc("GET /same",show)
	m.HandleFunc("GET /same",show)
	m.HandleFunc("POST /next",show)
}
func show(w http.ResponseWriter,r *http.Request){
	if http.MethodGet==r.Method{ return }
}`)
	if len(r.Issues) != 2 || len(r.Flows) != 1 {
		t.Fatal(r)
	}
	f := r.Flows[0]
	if f.Steps[0].Op != "method" || f.Steps[0].Value != "GET" {
		t.Fatal(f)
	}
	if f.Binding[0] != "POST" || len(f.Hooks) != 2 || len(f.Steps) != 2 || f.Steps[0].Then[0].Op != "finish" || f.Steps[1].Op != "finish" {
		t.Fatal(f)
	}
	files, err := flows.Generate(r)
	if err != nil || strings.Contains(string(files["flows.rb"]), "require_relative") {
		t.Fatal("unexpected response dependency")
	}
}

func TestBooleanComparisonDoesNotUseRubyTruthiness(t *testing.T) {
	r, _ := scan(t, one(`
		if ok:=first();false == ok{deny(w);return}
		if ok:=second();!(ok!=true){allow(w);return}
		deny(w)
	`))
	if len(r.Flows) != 1 {
		t.Fatal(r)
	}
	steps := r.Flows[0].Steps
	if steps[0].Op != "bool" || !steps[0].Not || steps[1].Op != "bool" || steps[1].Not {
		t.Fatal(steps)
	}
}
