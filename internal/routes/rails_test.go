package routes

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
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
	want := []Route{
		{"GET", "/", "depot#landing", file, 2},
		{"GET", "/desk/crates/ready", "courier/crates#ready", file, 5},
		{"POST", "/desk/crates/:code/reuse", "courier/crates#reuse", file, 6},
		{"GET", "/desk/crates/:crate_code/label", "courier/bags/tags#show", file, 8},
		{"GET", "/desk/crates/:code", "courier/crates#show", file, 4},
		{"PATCH", "/desk/crates/:code", "courier/crates#update", file, 4},
		{"PUT", "/desk/crates/:code", "courier/crates#update", file, 4},
		{"POST", "/calendar/:day", "shipping#show", file, 12},
		{"GET", "/calendar/:day", "shipping#show", file, 12},
		{"GET", "/open", "shipping#open", file, 13},
		{"DELETE", "/trail/*rest", "shipping#erase", file, 14},
	}
	if !slices.Equal(report.Routes, want) {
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
	if len(report.Issues) != 8 {
		t.Fatal(report.Issues)
	}
	for i, issue := range report.Issues {
		if issue.Line != i+2 || issue.File != "config/routes.rb" || issue.Reason == "" {
			t.Fatal(issue)
		}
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
