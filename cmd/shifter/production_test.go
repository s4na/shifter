package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/discovery"
)

func TestSelectProductionRoutes(t *testing.T) {
	root := t.TempDir()
	t.Setenv("RAILS_ENV", "development")
	fixture(t, root, "config/routes.rb", `Rails.application.routes.draw do
  if Rails.env.development?
    raise "never run input"
  else
    get "badges", to: ->(_) { [200, { "content-type" => "application/json" }, ["[]"]] }
  end
  get "preview", to: "badges#preview" if Rails.env.test?
  unless Rails.env.production?
    mount ExampleTools => "/tools"
  end
end`)
	for _, layer := range []string{"routes", "app", "project", "native"} {
		t.Run(layer, func(t *testing.T) {
			dst := filepath.Join(t.TempDir(), "output")
			if err := run([]string{layer, "to-go", root, dst}); err == nil {
				t.Fatal("ignored an unresolved condition")
			}
			if err := run([]string{layer, "--production", "to-go", root, dst}); err != nil {
				t.Fatal(err)
			}
			file := "shifted/routes.json"
			if layer == "routes" {
				file = "routes.json"
			}
			data, err := os.ReadFile(filepath.Join(dst, file))
			var r routes.Report
			if err != nil || json.Unmarshal(data, &r) != nil || !r.Production || len(r.Issues) != 0 ||
				len(r.Routes) != 1 || r.Routes[0].Path != "/badges" || r.Routes[0].Line != 5 {
				t.Fatalf("unexpected report %s (%v)", data, err)
			}
			if err := run([]string{layer, "--production", "to-rails", root, dst + "-reverse"}); err == nil {
				t.Fatal("accepted a production selector on Go input")
			}
		})
	}
}

func TestProductionKeepsUnknownConditions(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "config/routes.rb", `Rails.application.routes.draw do
  get "items", to: "items#index" if Rails.env.production?
  get "rest", to: "items#rest" unless Rails.env.development?
  get "hidden", to: "items#show" if Rails.env.production? && visible?
  get "opaque", to: "items#show" if Rails.env.production?(raise)
  if Rails.env.test?
    get "test", to: "items#test"
  elsif Rails.env.production?
    get "real", to: "items#real"
  end
  mount ExampleTools => "/more" if Rails.env.production?
end`)
	reg, err := discovery.RailsRoutes(root, true)
	if err != nil || len(reg.Issues) != 4 || len(reg.Routes) != 2 ||
		reg.Routes[0].Path != "/items" || reg.Routes[1].Path != "/rest" {
		t.Fatal(reg, err)
	}
}
