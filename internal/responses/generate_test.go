package responses

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, text string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "web.go"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func run(t *testing.T, dir, name string, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off")
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", name, err, data)
	}
	return data
}

// This is a hand-written fixture, never source supplied to the CLI.
const web = `package main
import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
)
type server struct{}
type ticket struct{}
func (s server) protect(next func(http.ResponseWriter,*http.Request,ticket)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Pass")!="yes"{w.WriteHeader(403);return}
		next(w,r,ticket{})
	}
}
func (s server) serve(w http.ResponseWriter,r *http.Request,t ticket){
	choice:=r.URL.Query().Get("choice")
	if choice=="error" { http.Error(w,"#{raise 'interpolation'}",http.StatusConflict);return }
	if choice=="not_found" { http.NotFound(w,r);return }
	if choice=="redirect" { http.Redirect(w,r,"/board?one=1&two=2",http.StatusSeeOther);return }
	if choice=="status" { w.WriteHeader(http.StatusNoContent);return }
	w.Header().Set("Content-Type","text/plain; charset=utf-8")
	io.WriteString(w,"line\nSHIFTER_JSON\n#{raise 'unexpected'}\\n")
}
func main() {
	s:=server{}
	m:=http.NewServeMux()
	m.HandleFunc("GET /tiles",s.protect(s.serve))
	m.HandleFunc("POST /tiles",s.protect(s.serve))
	out:=json.NewEncoder(os.Stdout)
	for _,method:=range []string{"GET","HEAD","POST"}{
		for _,choice:=range []string{"error","not_found","redirect","status","text","blocked"}{
			req:=httptest.NewRequest(method,"/tiles?choice="+choice,nil)
			if choice!="blocked" {req.Header.Set("X-Pass","yes")}
			w:=httptest.NewRecorder()
			m.ServeHTTP(w,req)
			headers:=map[string]string{}
			for k,v:=range w.Result().Header {headers[strings.ToLower(k)]=v[0]}
			body:=w.Body.String()
			if method=="HEAD"{body=""}
			out.Encode([]any{method,choice,w.Code,headers,body})
		}
	}
}
`

func TestRackMatchesSelectedResponses(t *testing.T) {
	dir := fixture(t, web)
	r, err := Go(dir)
	if err != nil || len(r.Responses) != 5 || len(r.Issues) != 0 {
		t.Fatalf("%v %+v", err, r)
	}
	for _, resp := range r.Responses {
		if len(resp.Bindings) != 2 || !resp.Bindings[0].Wrapped || !resp.Bindings[1].Wrapped {
			t.Fatal(resp)
		}
	}
	data, err := Generate(r, false)
	if err != nil {
		t.Fatal(err)
	}
	data["expected.jsonl"] = run(t, dir, "go", "run", "web.go")
	for name, b := range data {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	got := run(t, dir, "ruby", "-e", `
require "rack/mock"
require "rack/request"
require "rack/lint"
require_relative "responses"
handlers = JSON.parse(File.read("responses.json")).fetch("responses").to_h do |row|
  [row.fetch("kind"), ShiftedResponses.fetch(row.fetch("key"))]
end
begin
  ShiftedResponses.fetch("missing")
  abort "missing handler"
rescue KeyError
end
calls = 0
app = lambda do |env|
  next [403, {}, []] unless env["HTTP_X_PASS"] == "yes"
  choice = Rack::Request.new(env).GET.fetch("choice")
  calls += 1
  handlers.fetch(choice).call(env)
end
client = Rack::MockRequest.new(Rack::Lint.new(app))
File.foreach("expected.jsonl") do |line|
  method, choice, status, headers, body = JSON.parse(line)
  options = choice == "blocked" ? {} : {"HTTP_X_PASS"=>"yes"}
  res = client.request(method, "/tiles?choice=#{choice}", options)
  actual = [res.status, res.headers.to_h, res.body]
  abort "#{method} #{choice} #{actual.inspect}" unless actual == [status, headers, body]
end
puts calls
`)
	if strings.TrimSpace(string(got)) != "15" {
		t.Fatalf("guard did not stop all three denied requests: %s", got)
	}
}

func TestGenerateRejectsInvalidData(t *testing.T) {
	r := Response{Key: "web.go:1:1", File: "web.go", Line: 1, Column: 1, Kind: "redirect", Status: 302, Value: "/safe"}
	bad := []Response{r}
	for _, dest := range []string{"//example.invalid", "https://example.invalid", "relative", "/bad\nheader", "/%2Fexample.invalid", "/\\example.invalid"} {
		other := r
		other.Value = dest
		bad = append(bad, other)
	}
	bad[0].Key = "not the source location"
	for _, row := range bad {
		if _, err := Generate(Report{Responses: []Response{row}}, true); err == nil {
			t.Error("accepted", row)
		}
	}
	if _, err := Generate(Report{Responses: []Response{r, r}}, true); err == nil {
		t.Fatal("duplicate key")
	}
	if _, err := Generate(Report{}, true); err == nil {
		t.Fatal("empty report")
	}
	report := Report{Responses: []Response{r}, Issues: []Issue{{File: "web.go", Line: 2, Reason: "unresolved"}}}
	if _, err := Generate(report, false); err == nil {
		t.Fatal("partial report")
	}
	data, err := Generate(report, true)
	var back Report
	if err != nil || json.Unmarshal(data["responses.json"], &back) != nil || len(back.Issues) != 1 {
		t.Fatalf("lost diagnostics: %v", err)
	}
}

func TestEmptyTextDoesNotInferContentType(t *testing.T) {
	for _, media := range []string{"", "text/csv"} {
		for _, method := range []string{"GET", "POST", "HEAD"} {
			output := render(Response{Kind: "text", Status: 200, ContentType: media}, method)
			headers := output[1].(map[string]string)
			value, ok := headers["content-type"]
			if value != media || ok != (media != "") || len(output[2].([]string)) != 0 {
				t.Fatal(method, media, output)
			}
		}
	}
}
