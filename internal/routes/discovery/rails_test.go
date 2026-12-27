package discovery

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/s4na/shifter/internal/routes"
)

func railsFixture(t *testing.T, source string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "config"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config/routes.rb"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRailsRouteOrder(t *testing.T) {
	report, err := Rails(railsFixture(t, `Rails.application.routes.draw do
  root "depot#landing"
  namespace :courier, path: "/desk" do
    resources :crates, only: %i[show update], param: :code do
      collection { get :ready }
      member { post :reuse }
      scope module: :bags do
        resource :tag, path: "label", only: :show
      end
    end
  end
  match "/calendar/:day", to: "shipping#show", via: [:post,:get]
  get "open" => "shipping#open", as: :front
  delete "trail/*rest", to: "shipping#erase"
end`))
	if err != nil || len(report.Issues) > 0 {
		t.Fatal(err, report.Issues)
	}
	const file = "config/routes.rb"
	want := []routes.Route{
		{Method: "GET", Path: "/", Target: "depot#landing", File: file, Line: 2, PathStyle: routes.RailsNoFormat},
		{Method: "GET", Path: "/desk/crates/ready", Target: "courier/crates#ready", File: file, Line: 5, PathStyle: routes.RailsFormat},
		{Method: "POST", Path: "/desk/crates/:code/reuse", Target: "courier/crates#reuse", File: file, Line: 6, PathStyle: routes.RailsFormat},
		{Method: "GET", Path: "/desk/crates/:crate_code/label", Target: "courier/bags/tags#show", File: file, Line: 8, PathStyle: routes.RailsFormat},
		{Method: "GET", Path: "/desk/crates/:code", Target: "courier/crates#show", File: file, Line: 4, PathStyle: routes.RailsFormat},
		{Method: "PATCH", Path: "/desk/crates/:code", Target: "courier/crates#update", File: file, Line: 4, PathStyle: routes.RailsFormat},
		{Method: "PUT", Path: "/desk/crates/:code", Target: "courier/crates#update", File: file, Line: 4, PathStyle: routes.RailsFormat},
		{Method: "POST", Path: "/calendar/:day", Target: "shipping#show", File: file, Line: 12, PathStyle: routes.RailsFormat},
		{Method: "GET", Path: "/calendar/:day", Target: "shipping#show", File: file, Line: 12, PathStyle: routes.RailsFormat},
		{Method: "GET", Path: "/open", Target: "shipping#open", File: file, Line: 13, PathStyle: routes.RailsFormat},
		{Method: "DELETE", Path: "/trail/*rest", Target: "shipping#erase", File: file, Line: 14, PathStyle: routes.RailsFormat},
	}
	if !reflect.DeepEqual(report.Routes, want) {
		t.Fatalf("got %+v, want %+v", report.Routes, want)
	}
}

func TestRailsReportsDynamicDeclarations(t *testing.T) {
	dir := railsFixture(t, `Rails.application.routes.draw do
  raise "never execute input"
  get "pending", to: "picks#next" if enabled?
  resources :packages, constraints: { id: /[0-9]+/ }
  mount Portal => "/portal"
  get "inspect/#{raise}", to: "picks#show"
  post "submit", to: redirect("/done")
  get "test", to: "picks#show", on: :exit
  scope defaults: { format: :json } do
    resources :boxes, except: %i[show new edit create update destroy]
  end
end`)
	report, err := Rails(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Routes) != 1 || report.Routes[0].Target != "boxes#index" {
		t.Fatal(report.Routes)
	}
	if report.Routes[0].Defaults["format"] != (routes.Default{Value: "json", Symbol: true}) {
		t.Fatal(report.Routes)
	}
	if len(report.Issues) != 7 {
		t.Fatal(report.Issues)
	}
	for i, issue := range report.Issues {
		if issue.Line != i+2 || issue.File != "config/routes.rb" || issue.Reason == "" {
			t.Fatal(issue)
		}
	}
}

func TestRailsSegmentConstraints(t *testing.T) {
	registry, err := Rails(railsFixture(t, `Rails.application.routes.draw do
  get "/grades/:key", to: "rows#show", constraints: { key: /\d+/, format: :json }, as: :grade
  get "/p/:key", to: "rows#show", constraints: { key: /\d*/ }
  get "/q/:key", to: "rows#show", constraints: { key: /\d+/i }
  get "/r/:key", to: "rows#show", constraints: { missing: /\d+/ }
  get "/s/:key", to: "rows#show", constraints: { key: /#{raise}/ }
  get "/t/~:key", to: "rows#show", constraints: { key: /\d+/ }
  get "/u/:key-:next", to: "rows#show"
  get "/v/~:key", to: "rows#show"
end`))
	if err != nil || len(registry.Issues) != 6 || len(registry.Routes) != 2 {
		t.Fatal(registry, err)
	}
	if len(registry.NamedPaths) != 0 || registry.Routes[0].Extension != "json" ||
		!reflect.DeepEqual(registry.Routes[0].Digits, []string{"key"}) || registry.Routes[1].Path != "/v/~:key" {
		t.Fatal(registry)
	}
}

func TestRailsInputErrors(t *testing.T) {
	dir := railsFixture(t, "Rails.application.routes.draw do")
	if _, err := Rails(dir); err == nil {
		t.Fatal("accepted invalid syntax")
	}
	root := t.TempDir()
	outside := railsFixture(t, "Rails.application.routes.draw { root \"depot#landing\" }")
	if err := os.Symlink(filepath.Join(outside, "config"), filepath.Join(root, "config")); err != nil {
		t.Fatal(err)
	}
	if _, err := Rails(root); err == nil {
		t.Fatal("followed external symlink")
	}
}

func TestRailsRejectsUnrepresentableDefaults(t *testing.T) {
	report, err := Rails(railsFixture(t, `Rails.application.routes.draw do
  get "one", to: "entries#one", defaults: { edition: 3 }
  get "two", to: "entries#two", defaults: { locale: ask }
  get "three", to: "entries#three", defaults: { action: "override" }
  defaults controller: "entries" do
    get "four", to: "entries#four"
  end
  scope defaults: { "key" => "value" } do
    get "five", to: "entries#five"
  end
  get "six", to: "entries#six", defaults: { view: "a\nb" }
  get "seven", to: "entries#seven", defaults: { list: ["a"] }
  get "eight", to: "entries#eight", defaults: { :"key;" => :x }
  get "nine", to: "entries#nine", defaults: { view: :"x!" }
  get "ok", to: "entries#start"
end`))
	if err != nil || len(report.Issues) != 9 || len(report.Routes) != 1 || report.Routes[0].Path != "/ok" {
		t.Fatal(err, report)
	}
}

func TestRejectAmbiguousFormat(t *testing.T) {
	report, err := Rails(railsFixture(t, `Rails.application.routes.draw do
  get "duplicate/:format", to: "files#show"
  get "custom/:id", to: "files#show", format: :json
  get "plain/:format", to: "files#show", format: false
end`))
	if err != nil || len(report.Issues) != 2 || len(report.Routes) != 1 || report.Routes[0].Path != "/plain/:format" || report.Routes[0].PathStyle != routes.RailsNoFormat {
		t.Fatal(err, report)
	}
}

func TestLiteralFormatRequiresAnOptionalExtension(t *testing.T) {
	root := railsFixture(t, `Rails.application.routes.draw do
  scope constraints: {format: :html} do
   get "/open", to:"bins#show"
   get "/raw", to:"bins#show", format:false
   get "/", to:"bins#show"
  end
  get "/multiple", to:"bins#show", constraints:{format: "xml|json"}
  get "/custom", to:"bins#show", constraints:{format: /xml/}
  get "/other", to:"bins#show", constraints:{format: "html", host: "example.invalid"}
  get "/dynamic", to:"bins#show", constraints: picker
end`)
	rule, err := Rails(root)
	if err != nil || len(rule.Routes) != 1 || rule.Routes[0].Extension != "html" || len(rule.Issues) != 6 {
		t.Fatal(rule, err)
	}
}

func TestGetRedirects(t *testing.T) {
	root := railsFixture(t, `Rails.application.routes.draw do
  namespace :archive do
    get "old", to: redirect("/latest", status: 308)
  end
  get "note/:slug" => redirect { |p, req| "#{req.script_name}/notes/#{p[:slug]}" }
  get "miss/:key", to: redirect { |p, req| "#{req.script_name}/notes/#{p[:other]}" }
  get "bad", to: redirect("//elsewhere.invalid/a")
  get "macro", to: redirect("/users/%{id}")
  get "status", to: redirect("/ok", status: 200)
  get "danger/:key", to: redirect { |p, req| "#{req.script_name}/notes/#{exit; p[:key]}" }
  get "move/:key", to: redirect { |p, req| "#{req.script_name}/notes/#{p[:key]}" if allowed? }
  get "wrong/:key", to: redirect { |p, req| "#{p.script_name}/notes/#{p[:key]}" }
  get "other", to: redirect("/new") { exit }
  get "unsafe", to: redirect("/a", host: "example.invalid")
  get "deep/:key", to: redirect { |p, req| "#{req.script_name}/notes/#{p[:key]}"; exit }
  get "normal", to: "items#list"
end`)
	got, err := Rails(root)
	if err != nil || len(got.Routes) != 3 || len(got.Issues) != 10 {
		t.Fatal(err, got)
	}
	if got.Routes[0].Target != "redirect:308:/latest" || got.Routes[0].Path != "/archive/old" ||
		got.Routes[1].Target != "redirect:301:/notes/:slug" || got.Routes[2].Target != "items#list" {
		t.Fatal(got)
	}
}
