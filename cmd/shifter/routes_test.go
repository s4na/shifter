package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T, root, name, data string) {
	t.Helper()
	file := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func dispatch(t *testing.T, dir, program string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), program, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", program, err, out)
	}
}

func TestRouterToGo(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "config/routes.rb", `Rails.application.routes.draw do
  get "shelves/pinned", to: "shelves#pinned"
  resources :shelves, only: :show do
    resources :labels, only: :update
  end
  match "/shelves/pinned", via: :head, to: "shelves#metadata"
  get ENV.fetch("DYNAMIC"), to: "shelves#index"
end`)
	out := filepath.Join(t.TempDir(), "shifted")
	if run([]string{"routes", "to-go", root, out}) == nil {
		t.Fatal("unexpected success for a dynamic route")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("created output for a partial conversion")
	}
	args := []string{"routes", "--partial", "to-go", root, out}
	if err := run(args); err != nil {
		t.Fatal(err)
	}
	if err := run(args); !os.IsExist(err) {
		t.Fatalf("expected fresh directory check, got %v", err)
	}
	fixture(t, out, "router_test.go", `package shifted
import (
    "fmt"
    "net/http"
    "net/http/httptest"
    "testing"
)
func TestDispatch(t *testing.T) {
    if _, err := Bind(func(Route)(http.Handler,error){return nil,nil}); err == nil { t.Fatal("unbound") }
    h, err := Bind(func(route Route) (http.Handler,error) {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            fmt.Fprint(w, route.Target, "/", r.PathValue("shelf_id"), "/", r.PathValue("id"))
        }), nil
    })
    if err != nil { t.Fatal(err) }
    for _, c := range []struct{ verb, path, want string; status int }{
        {"GET", "/shelves/pinned", "shelves#pinned//", 200},
        {"HEAD", "/shelves/pinned", "shelves#metadata//", 200},
        {"HEAD", "/shelves/a", "shelves#show//a", 200},
        {"GET", "/shelves/A%2FB", "shelves#show//A/B", 200},
        {"PATCH", "/shelves/a/labels/5", "labels#update/a/5", 200},
        {"PUT", "/shelves/a/labels/6", "labels#update/a/6", 200},
        {"DELETE", "/shelves/a", "", 404},
    } {
        rec := httptest.NewRecorder()
        h.ServeHTTP(rec, httptest.NewRequest(c.verb, c.path, nil))
        if rec.Code != c.status || c.want != "" && rec.Body.String()!=c.want {t.Fatal(c,rec.Code,rec.Body)}
    }
}
`)
	dispatch(t, out, "go", "test", "router.go", "router_test.go")
}

func TestRouterToRails(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "web.go", `package web
import "net/http"
func Register(m *http.ServeMux) {
  m.HandleFunc("GET /{$}", Home)
  m.HandleFunc("GET /bins/{item}", Read)
  m.HandleFunc("PATCH /bins/{item}", Update)
  m.HandleFunc("GET /files/{rest...}", Download)
}
func Home(http.ResponseWriter, *http.Request) {}
func Read(http.ResponseWriter, *http.Request) {}
func Update(http.ResponseWriter, *http.Request) {}
func Download(http.ResponseWriter, *http.Request) {}
`)
	out := filepath.Join(t.TempDir(), "shifted")
	if err := run([]string{"routes", "to-rails", root, out}); err != nil {
		t.Fatal(err)
	}
	dispatch(t, out, "ruby", "-e", `
require "action_controller"
require "rack/mock"
require "rails"
class FixtureApp < Rails::Application
  config.root = Dir.pwd
  config.logger = Logger.new(nil)
end
routes = Rails.application.routes
Rails.application.config.x.shifted_resolver = ->(route) { nil }
begin
  load "config/routes.rb"
  abort "unbound"
rescue ArgumentError => e
  raise unless e.message == "missing Rack application"
end
Rails.application.config.x.shifted_resolver = lambda do |route|
    lambda do |env|
      params = env.fetch("action_dispatch.request.path_parameters")
      [201, {}, [route.fetch("target") + "/" + (params[:item] || params[:rest]).to_s]]
    end
end
load "config/routes.rb"
client = Rack::MockRequest.new(routes)
[["GET", "/", "Home/"], ["GET", "/bins/a.b", "Read/a.b"],
 ["PATCH", "/bins/6", "Update/6"], ["GET", "/files/one/two", "Download/one/two"]].each do |verb, path, expected|
  res = client.request(verb, path)
  abort "#{path} #{res.status} #{res.body}" unless res.status == 201 && res.body == expected
end
abort unless client.delete("/bins/6").status == 404
`)
}
