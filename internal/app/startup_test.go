package app

import (
	"strings"
	"testing"
)

const configuredAPI = `package main
import (
 "embed"
 "net/http"
 "log"
 "os"
 "html/template"
 "log/slog"
)
var pages embed.FS
func hello(w http.ResponseWriter, r *http.Request) {
 w.Header().Set("Content-Type","text/plain")
 w.WriteHeader(http.StatusCreated)
 w.Write([]byte("hello"))
}
func label(t *template.Template) http.HandlerFunc {
 return func(w http.ResponseWriter, r *http.Request) { t.Execute(w,nil) }
}
func main() {
 address := os.Getenv("EXAMPLE_ADDR")
 if address=="" { address="localhost:8400" }
 slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))
 tmpl, issue := template.ParseFS(pages, "*.html")
 if issue!=nil { panic(issue) }
 http.HandleFunc("POST /hi", hello)
 http.HandleFunc("GET /label", label(tmpl))
 log.Fatal(http.ListenAndServe(address,nil))
}`

func TestPartialDefaultStartup(t *testing.T) {
	source := configuredAPI
	dir := serverFixture(t, map[string][]byte{"service.go": []byte(source)})
	p, err := Inspect("to-rails", dir)
	if err != nil || len(p.Routes) != 2 || len(p.Endpoints) != 1 || p.Endpoints[0].Route.Path != "/hi" ||
		len(p.Issues) != 2 || !strings.Contains(p.Issues[1].Reason, "initialization") {
		t.Fatal(p, err)
	}
	if _, err := Generate("to-rails", p, false); err == nil {
		t.Fatal("lost startup diagnostic")
	}
	out, err := Generate("to-rails", p, true)
	if err != nil {
		t.Fatal(err)
	}
	replies := frameworkResponses(t, serverFixture(t, out), [][3]string{{"POST", "/hi", ""}, {"GET", "/label", ""}}, false)
	if replies[0].Status != 201 || replies[0].Body != "hello" || replies[1].Status != 501 {
		t.Fatal(replies)
	}
	for _, change := range [][2]string{
		{"pages,", "os.DirFS(\".\"),"},
		{"address,nil", "address,http.DefaultServeMux"},
		{"address,nil", "address,outer()"},
		{"if issue!=nil { panic(issue) }", "if issue!=nil { return }"},
		{"slog.SetDefault", "other.SetDefault"},
		{"http.HandleFunc(\"POST", "configure(); http.HandleFunc(\"POST"},
	} {
		in := strings.Replace(source, change[0], change[1], 1)
		bad, err := Inspect("to-rails", serverFixture(t, map[string][]byte{"server.go": []byte(in)}))
		if in == source || err != nil || len(bad.Endpoints) > 0 {
			t.Fatal(change, bad, err)
		}
	}
}
