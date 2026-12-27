package router

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPathStyles(t *testing.T) {
	// Execute only the synthetic request fixtures defined here.
	rails := railsFixture(t, `Rails.application.routes.draw do
  get "/bins/fixed", to: "bins#fixed"
  get "/bins/:id", to: "bins#show", defaults: { format: :json }
  get "/raw/:id", to: "bins#show", format: false
  get "/files/*id", to: "bins#show"
  get "/archive/*id", to: "bins#show", format: false
  scope constraints: { format: :html }, defaults: { format: "html" } do
    get "/notes/:id", to: "bins#show"
    get "/tree/*id", to: "bins#show"
  end
  get "/notes/:id", to: "bins#show", constraints: { format: "json" }
  get "/free/:id", to: "bins#show"
  match "/preflight/:id", to: "bins#show", via: :options
  get "/scales/:band/weights/:id", to: "bins#show", constraints: { band: /\d+/, id: /[0-9]+/ }
  get "/meters/:id", to: "bins#show", format: false, constraints: { id: /\d+/ }
  get "/meters/loose/:id", to: "bins#show"
  get "/labels/~:id", to: "bins#show"
end`)
	gopkg := saveRouter(t, map[string][]byte{"server.go": []byte(`package server
import "net/http"
func Register(m *http.ServeMux) { m.HandleFunc("GET /keys/{id}", show) }
func show(http.ResponseWriter, *http.Request) {}
`)})
	convert := func(direction, src string) string {
		report, err := Inspect(direction, src, "")
		if err != nil || len(report.Issues) > 0 {
			t.Fatal(err, report)
		}
		code, err := Generate(direction, report, false)
		if err != nil {
			t.Fatal(err)
		}
		return saveRouter(t, code)
	}
	goFromRails := convert("to-go", rails)
	backRails := convert("to-rails", goFromRails)
	rootTail := saveRouter(t, map[string][]byte{"server.go": []byte(`package main
import "net/http"
func main() {
	http.HandleFunc("GET /fixed", fixed)
	http.HandleFunc("GET /{id...}", other)
}
`)})
	tailRails := convert("to-rails", rootTail)
	tailGo := convert("to-go", tailRails)
	railsFromGo := convert("to-rails", gopkg)
	backGo := convert("to-go", railsFromGo)

	run := func(dir, want, program string, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), program, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off")
		out, err := cmd.Output()
		if err != nil {
			if failure, ok := err.(*exec.ExitError); ok {
				t.Fatal(err, string(failure.Stderr))
			}
			t.Fatal(err)
		}
		if string(out) != want {
			t.Fatalf("%s got %q, want %q", program, out, want)
		}
	}
	railsDispatch := func(dir string, paths []string, want string) {
		run(dir, want, "ruby", append([]string{"-e", `
require "action_controller"
require "rails"
require "rack/mock"
class TestApp < Rails::Application
  config.root = Dir.pwd
  config.logger = Logger.new(nil)
end
class BinsController < ActionController::API
  def fixed
    head :ok
  end
  def show
    head :ok
  end
end
Rails.application.config.x.shifted_resolver = lambda do |route|
  ->(_env) { [200, {}, []] }
end
load "config/routes.rb"
ARGV.each do |path|
  env = Rack::MockRequest.env_for(path, method: path.start_with?("/preflight/") ? "OPTIONS" : "GET")
  status, _, body = Rails.application.routes.call(env)
  values = env.fetch("action_dispatch.request.path_parameters", {})
  puts [status, values[:id], values[:format]].join("|")
  body.close if body.respond_to?(:close)
end
`}, paths...)...)
	}
	goDispatch := func(dir string, paths []string, want string) {
		err := os.WriteFile(filepath.Join(dir, "probe_test.go"), []byte(`package shifted
import("fmt";"net/http";"net/http/httptest";"os";"testing";"strings")
func TestPaths(t *testing.T){
 h,err:=Bind(func(Route)(http.Handler,error){
   return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
    w.Header().Set("ID", r.PathValue("id"));w.Header().Set("Format", r.PathValue("format"))
   }),nil
 })
 if err!=nil{ t.Fatal(err) }
 for _,path:=range os.Args[1:]{
  if path[0]!='/'{continue}
  w:=httptest.NewRecorder()
  verb:="GET";if strings.HasPrefix(path,"/preflight/"){verb="OPTIONS"}
  h.ServeHTTP(w,httptest.NewRequest(verb,path,nil))
  fmt.Printf("%d|%s|%s\n", w.Code,w.Header().Get("ID"),w.Header().Get("Format"))
 }
}
`), 0600)
		if err != nil {
			t.Fatal(err)
		}
		run(dir, "", "go", "test", "-c", "-o", "probe", "router.go", "probe_test.go")
		run(dir, want+"PASS\n", "./probe", paths...)
	}
	var paths []string
	var expected strings.Builder
	for _, tc := range []struct{ path, result string }{
		{"/bins/2.json", "200|2|json"},
		{"/bins/16.xml?format=txt", "200|16|xml"},
		{"/bins/west", "200|west|json"},
		{"/bins/fixed.csv", "200||csv"},
		{"/bins/a.b.c", "404||"},
		{"/bins/a%2Eb.xml", "200|a.b|xml"},
		{"/bins/a.", "404||"},
		{"/raw/2.json", "404||"},
		{"/raw/a%2Eb", "200|a.b|"},
		{"/files/one/a.tar.gz", "200|one/a.tar|gz"},
		{"/archive/one/a.tar.gz", "200|one/a.tar.gz|"},
		{"/notes/week", "200|week|html"},
		{"/notes/a.html", "200|a|html"},
		{"/notes/a.json", "200|a|json"},
		{"/notes/a.txt", "404||"},
		{"/notes/a.HTML", "404||"},
		{"/notes/a.%68tml", "404||"},
		{"/notes/a%2Etxt.html", "200|a.txt|html"},
		{"/notes/a?format=txt", "200|a|html"},
		{"/tree/a/b.html", "200|a/b|html"},
		{"/tree/a/b.json", "200|a/b.json|html"},
		{"/free/a.txt", "200|a|txt"},
		{"/preflight/7.json", "200|7|json"},
		{"/scales/01/weights/002.json", "200|002|json"},
		{"/scales/red/weights/9", "404||"},
		{"/scales/2/weights/9b", "404||"},
		{"/scales/2/weights/%39", "404||"},
		{"/meters/9", "200|9|"},
		{"/meters/9.xml", "404||"},
		{"/meters/loose/hi", "200|hi|"},
		{"/labels/~abc.csv", "200|abc|csv"},
		{"/labels/abc", "404||"},
	} {
		paths = append(paths, tc.path)
		expected.WriteString(tc.result + "\n")
	}
	want := expected.String()
	railsDispatch(rails, paths, want)
	goDispatch(goFromRails, paths, want)
	railsDispatch(backRails, paths, want)
	paths = []string{"/keys/a.b.c", "/keys/id.json"}
	want = "200|a.b.c|\n200|id.json|\n"
	railsDispatch(railsFromGo, paths, want)
	goDispatch(backGo, paths, want)
	paths = []string{"/", "/fixed", "/other", "/tree/a.b"}
	want = "200||\n200||\n200|other|\n200|tree/a.b|\n"
	railsDispatch(tailRails, paths, want)
	goDispatch(tailGo, paths, want)
}
