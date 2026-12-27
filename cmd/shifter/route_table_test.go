package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRouterTable(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "web.go", `package web
import "net/http"
type Rule struct { Method, Path, Target, Action string }
const root = "/waves/"
var Guide = []Rule{
  {Method: http.MethodGet, Path: root+"latest(.:format)", Target: "fixed"},
  {Method: "GET", Path: root+":number(.:format)", Target: "summary", Action: "#{raise 'unexpected'}"},
  {Method: http.MethodHead, Path: root+"latest(.:format)", Target: "meta"},
  {Method: "GET", Path: "/reports/~:tag(.:format)", Target: "draft"},
  {Method: "POST", Path: "/pattern/*key(.:format)", Target: "append"},
  {Method: "DELETE", Path: "/keys/:id", Target: "purge"},
}`)
	rails := filepath.Join(t.TempDir(), "rails")
	restored := filepath.Join(t.TempDir(), "go")
	if err := run([]string{"routes", "--table", "Guide", "to-rails", root, rails}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"routes", "to-go", rails, restored}); err != nil {
		t.Fatal(err)
	}
	// Both probes check the selected target, captured value, format and action.
	const requests = `[
  ["GET", "/waves/latest.json", "fixed||json|"],
  ["HEAD", "/waves/latest.json", "meta||json|"],
  ["GET", "/waves/a%2Eb.json", "summary|a.b|json|#{raise 'unexpected'}"],
  ["HEAD", "/waves/8", "summary|8||#{raise 'unexpected'}"],
  ["GET", "/reports/~tag", "draft|tag||"],
  ["GET", "/reports/~tag.xml", "draft|tag|xml|"],
  ["GET", "/reports/~", ""],
  ["GET", "/reports/tag", ""],
  ["POST", "/pattern/a/b.c.xml", "append|a/b.c|xml|"],
  ["DELETE", "/keys/stroke", "purge|stroke||"],
  ["DELETE", "/keys/stroke.xml", ""]
]`
	fixture(t, rails, "requests.json", requests)
	dispatch(t, rails, "ruby", "-e", `
require "rails"
require "action_controller"
require "rack/mock"
class Probe < Rails::Application
  config.root = Dir.pwd
  config.logger = Logger.new(nil)
end
Rails.application.config.x.shifted_resolver = lambda do |route|
  lambda do |env|
    params = env.fetch("action_dispatch.request.path_parameters")
    key = params.values_at(:number, :tag, :key, :id).compact.first
    result = [route.fetch("target"), key, params[:format], route["action"]].join("|")
    [200, {"x-result" => result}, []]
  end
end
load "config/routes.rb"
client = Rack::MockRequest.new(Rails.application.routes)
JSON.parse(File.read("requests.json")).each do |method, path, expected|
  res = client.request(method, path)
  status = expected.empty? ? 404 : 200
  abort "#{path} #{res.status} #{res['x-result']}" unless res.status == status && res["x-result"].to_s == expected
end
`)
	fixture(t, restored, "requests.json", requests)
	fixture(t, restored, "probe_test.go", `package shifted
import (
  "encoding/json"
  "net/http"
  "net/http/httptest"
  "os"
  "strings"
  "testing"
)
func TestDispatch(t *testing.T) {
  router, err := Bind(func(route Route) (http.Handler, error) {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
      key := r.PathValue("number") + r.PathValue("tag") + r.PathValue("key") + r.PathValue("id")
      w.Header().Set("X-Result", strings.Join([]string{route.Target, key, r.PathValue("format"), route.Action}, "|"))
    }), nil
  })
  if err != nil { t.Fatal(err) }
  data, err := os.ReadFile("requests.json")
  if err != nil { t.Fatal(err) }
  var requests [][3]string
  if err := json.Unmarshal(data, &requests); err != nil { t.Fatal(err) }
  for _, c := range requests {
    w := httptest.NewRecorder()
    router.ServeHTTP(w, httptest.NewRequest(c[0], c[1], nil))
    status := 200
    if c[2] == "" { status = 404 }
    if w.Code != status || w.Header().Get("X-Result") != c[2] { t.Error(c, w.Code, w.Header()) }
  }
}
`)
	dispatch(t, restored, "go", "test", "router.go", "probe_test.go")
}

func TestRouterTablePartial(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "api.go", `package api
var guide = []struct{Method, Path, Target string}{
  {Method: "GET", Path: "/waves", Target: "index"},
  {Method: "GET", Path: dynamic(), Target: "dynamic"},
}`)
	out := filepath.Join(t.TempDir(), "out")
	for _, args := range [][]string{
		{"routes", "--table"},
		{"routes", "--table", "", "to-rails", root},
		{"routes", "--table", "guide", "to-go", root},
		{"app", "--table", "guide", "to-rails", root},
		{"routes", "--table", "guide", "to-rails", root, out},
	} {
		if run(args) == nil {
			t.Errorf("accepted %v", args)
		}
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("partial output created: %v", err)
	}
	if err := run([]string{"routes", "--partial", "--table", "guide", "to-rails", root, out}); err != nil {
		t.Fatal(err)
	}
	if run([]string{"routes", "to-go", out, out + "-back"}) == nil {
		t.Fatal("lost issue on reverse conversion")
	}
}
