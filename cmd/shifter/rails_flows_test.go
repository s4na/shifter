package main

import (
	_ "embed"
	"path/filepath"
	"strings"
	"testing"
)

//go:embed testdata/rails_flows_test.go
var actionProbe string

// Only this hand-written fixture is run as a Rails application.
func TestRailsFlowPreservesOrderAndReturns(t *testing.T) {
	root := t.TempDir()
	appFile(t, root, "config/routes.rb", `Rails.application.routes.draw do
  get "preview", to: "samples#show"
  get "copy", to: "samples#show"
  post "submit", to: "samples#show"
  get "bundle/*file", to: "samples#show", format: false
end`)
	appFile(t, root, "controller.rb", `class SamplesController < ActionController::Base
  before_action :check_user
  def show
    return head :forbidden unless member?
    mark!
    self.respond_to do |format|
      format.json { render json: { ok: true } }
      format.html { redirect_to "/next" }
      format.text { render plain: "sample" }
    end
  end
  private
  def check_user
    EVENTS << "around"
    head :unauthorized if params[:role] == "anonymous"
  end
  def member?
    EVENTS << "predicate"
    params[:role] == "member"
  end
  def mark!
    EVENTS << "run"
  end
end`)
	dest := filepath.Join(t.TempDir(), "app")
	if err := run([]string{"project", "--partial", "to-go", root, dest}); err != nil {
		t.Fatal(err)
	}
	projectProcess(t, root, "ruby", "-e", `
require "rails"
require "action_controller/railtie"
class Example < Rails::Application
  config.root = Dir.pwd
  config.load_defaults 8.1
  config.action_controller.allow_forgery_protection = false
  config.eager_load = false
  config.logger = Logger.new(File::NULL)
  config.secret_key_base = SecureRandom.hex(64)
end
EVENTS = []
require_relative "controller"
Rails.application.initialize!
client = Rack::MockRequest.new(Rails.application)
media = {"html"=>"text/html", "json"=>"application/json", "text"=>"text/plain"}
matrix = %w[preview copy].product(%w[anonymous visitor member], media.keys).map do |path, role, format|
  [path, role, format, media.fetch(format)]
end
matrix += [
  ["bundle/*file", "member", "json", nil],
  ["bundle/*file", "member", "json", "application/json, */*;q=0.3"],
  ["bundle/*file", "member", "text", "text/plain"],
  ["bundle/*file", "member", "html", "text/plain", "", "html"],
  ["copy", "member", "json", "*/*"],
  ["copy", "visitor", "html", "*/*"],
  ["copy", "member", "html", nil],
  ["copy", "member", "html", "application/json, */*;q=0.8"],
  ["copy", "member", "json", "text/yaml, application/json"],
  ["preview", "member", "text", "application/json", "", "text"],
  ["preview", "member", "html", "application/json", ".html", "text"],
  ["submit", "member", "json", "text/html", "", nil, "application/json", %q({"format":"json"})],
  ["submit", "member", "text", "application/json", "", nil, "application/x-www-form-urlencoded", "format=text"],
  ["submit", "member", "text", "text/html", "", "text", "application/json", %q({"format":"json"})]
]
rows = matrix.map do |path, role, format, accept, suffix, query, kind, input|
  EVENTS.clear
  method = input ? "POST" : "GET"
  url = "/#{path.sub('*file', 'item.json')}#{suffix}?role=#{role}"
  url += "&format=#{query}" if query
  env = {"HTTP_ACCEPT"=>accept, "HTTP_HOST"=>"127.0.0.1", "CONTENT_TYPE"=>kind, input:}.compact
  res = client.request(method, url, env)
  {path: "/#{path}", url:, method:, role:, format:, accept:, kind:, input:, status: res.status, media: res["Content-Type"].to_s,
   location: res["Location"].to_s, body: res.body, events: EVENTS.dup}
end
File.write(ARGV.fetch(0), JSON.generate(rows))
`, filepath.Join(dest, "expected.json"))
	appFile(t, dest, "probe_test.go", actionProbe)
	projectProcess(t, dest, "go", "test", "-count=1", "-mod=readonly", "./...")
}

func TestRailsFlowWithoutResponseLibrary(t *testing.T) {
	root := t.TempDir()
	appFile(t, root, "config/routes.rb", `Rails.application.routes.draw do
  get "sample", to: "samples#show"
end`)
	appFile(t, root, "controller.rb", `class SamplesController < ApplicationController
  def show
    if present?
      show_record
    else
      show_empty
    end
  end
end`)
	dest := filepath.Join(t.TempDir(), "app")
	if err := run([]string{"project", "--partial", "to-go", root, dest}); err != nil {
		t.Fatal(err)
	}
	code := projectFile(t, dest, "handlers.go")
	appFile(t, dest, "handlers.go", strings.Replace(code, "map[Binding]http.Handler{}",
		`map[Binding]http.Handler{{"GET", "/sample", "samples#show"}: sampleHandler()}`, 1))
	appFile(t, dest, "finish.go", `package main
import (
  "net/http"
  "example.invalid/translated/parts/flows"
)
func sampleHandler() http.HandlerFunc {
  finish := func(status int) flows.Hook {
    return func(*http.Request, flows.State) flows.Outcome {
      return flows.Outcome{Stop: func(w http.ResponseWriter, _ *http.Request){ w.WriteHeader(status) }}
    }
  }
  return flows.Bind(flows.Binding{"GET", "/sample", "samples#show"}, flows.Hooks{
    Around: func(_ *http.Request, _ flows.State, next func() http.HandlerFunc) http.HandlerFunc {
      return next()
    },
    Steps: map[string]flows.Hook{
      "controller.rb:3:8": func(r *http.Request, _ flows.State) flows.Outcome {
        return flows.Outcome{Choice:r.URL.Query().Get("present")}
      },
      "controller.rb:4:7": finish(200),
      "controller.rb:6:7": finish(404),
    },
  })
}`)
	appFile(t, dest, "finish_test.go", `package main
import (
  "net/http/httptest"
  "testing"
)
func TestFinish(t *testing.T) {
  h, err := Handler(nil)
  if err != nil { t.Fatal(err) }
  for choice, status := range map[string]int{"true":200, "false":404, "unknown":501, "":501} {
    w := httptest.NewRecorder()
    h.ServeHTTP(w, httptest.NewRequest("GET", "/sample?present="+choice, nil))
    if w.Code != status { t.Fatal(choice, w.Code) }
  }
}`)
	projectProcess(t, dest, "go", "test", "-count=1", "-mod=readonly", "./...")
}

func TestRailsFlowNestedFormats(t *testing.T) {
	root := t.TempDir()
	appFile(t, root, "config/routes.rb", `Rails.application.routes.draw do
  get "nested", to: "choices#show"
end`)
	appFile(t, root, "controller.rb", `class ChoicesController < ActionController::Base
  def show
    respond_to do |outer|
      outer.json do
        respond_to do |inner|
          inner.html { record!; head :no_content }
        end
      end
      outer.text do
        respond_to { |inner| inner.text { head :no_content } }
      end
      outer.html { head :created }
    end
  end
end`)
	dest := filepath.Join(t.TempDir(), "app")
	if err := run([]string{"project", "--partial", "to-go", root, dest}); err != nil {
		t.Fatal(err)
	}
	appFile(t, dest, "nested_test.go", `package main
import (
  "net/http"
  "net/http/httptest"
  "testing"

  "example.invalid/translated/parts/flows"
)
func TestFormatConflict(t *testing.T) {
  h := flows.Bind(flows.Binding{"GET","/nested","choices#show"}, flows.Hooks{
    StandardFormats: true,
    Around: func(_ *http.Request, _ flows.State, next func() http.HandlerFunc) http.HandlerFunc {return next()},
    Steps: map[string]flows.Hook{
      "controller.rb:6:24": func(*http.Request, flows.State) flows.Outcome{
        t.Error("ran an operation after a conflicting format selection")
        return flows.Outcome{}
      },
    },
  })
  for accept, want := range map[string]int{"*/*":501, "application/json,text/html":501, "text/plain":204, "text/html":201} {
    r := httptest.NewRequest("GET","/nested",nil)
    r.Header.Set("Accept",accept)
    w := httptest.NewRecorder()
    h(w,r)
    if w.Code!=want {t.Errorf("Accept %s status %d, want %d",accept,w.Code,want)}
  }
}`)
	projectProcess(t, dest, "go", "test", "-count=1", "-mod=readonly", "./...")
}
