package responses

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJSONObjectAndUnresolvedWriter(t *testing.T) {
	dir := fixture(t, `package web
import ("net/http";codec "encoding/json";"time")
func setup(m *http.ServeMux){
    m.HandleFunc("GET /known",func(w http.ResponseWriter,r *http.Request){
        w.Header().Set("Content-Type","application/json")
        w.WriteHeader(202)
        codec.NewEncoder(w).Encode(struct{Number int; Made string}{3,time.Now().UTC().Format(time.RFC3339)})
    })
    m.HandleFunc("POST /fixed",func(w http.ResponseWriter,r *http.Request){
        codec.NewEncoder(w).Encode(struct{OK bool}{true})
    })
    m.HandleFunc("GET /guarded",func(w http.ResponseWriter,r *http.Request) {
        if !permitted(w,r) { return }
        w.Header().Set("Content-Type","application/json")
        codec.NewEncoder(w).Encode(struct{Label string; Made string}{"#{2+2}<&>",time.Now().UTC().Format(time.RFC3339)})
    })
}`)
	report, err := Go(dir)
	if err != nil || len(report.Responses) != 3 || len(report.Issues) == 0 {
		t.Fatal(err, report)
	}
	if _, err := Generate(report, false); err == nil {
		t.Fatal("expected explicit partial generation")
	}
	files, err := Generate(report, true)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	result := run(t, dir, "ruby", "-e", `
require_relative "responses"
rows = JSON.parse(File.read("responses.json")).fetch("responses")
rows.sort_by! { |r| r.fetch("line") }
a, b, c = rows.map { |r| r.fetch("key") }
abort unless rows.last.values_at("kind", "status") == ["json_body", 0]
def Time.now = Time.utc(2028, 2, 29, 12, 14, 58)
headers = {"content-type"=>"application/json"}
app = ShiftedResponses.fetch(a)
abort unless app.call("REQUEST_METHOD"=>"GET") == [202, headers, [%({"Number":3,"Made":"2028-02-29T12:14:58Z"}\n)]]
abort unless app.call("REQUEST_METHOD"=>"HEAD") == [202, headers, []]
abort unless ShiftedResponses.fetch(b).call("REQUEST_METHOD"=>"POST") == [200, {"content-type"=>"text/plain; charset=utf-8"}, [%({"OK":true}\n)]]
begin
    ShiftedResponses.fetch(c)
    abort "unresolved effects must not produce a complete reply"
rescue KeyError
end
abort unless ShiftedResponses.json_body(c) == '{"Label":"#{2+2}\u003c\u0026\u003e","Made":"2028-02-29T12:14:58Z"}'+"\n"
def Time.now = Time.utc(2028, 2, 29, 12, 14, 59)
abort unless app.call("REQUEST_METHOD"=>"GET").last.first.include?("12:14:59Z")
puts "ok"
`)
	if strings.TrimSpace(string(result)) != "ok" {
		t.Fatal(string(result))
	}
}
