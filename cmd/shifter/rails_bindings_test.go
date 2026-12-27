package main

import (
	_ "embed"
	"path/filepath"
	"strings"
	"testing"
)

//go:embed testdata/rails_bindings_test.go
var bindingCheck string

func TestRailsProjectBindsTheSelectedPathExactlyOnce(t *testing.T) {
	root := t.TempDir()
	appFile(t, root, "config/routes.rb", `Rails.application.routes.draw do
  get "/cards/:slug", to: "cards#show"
  post "/cards/:slug", to: "cards#show"
  get "/alias/:slug", to: "cards#show"
  get "/missing/:slug", to: "cards#show"
  get "/wrong/:slug", to: "cards#show"
  get "/both/:slug", to: "cards#show"
  get "/twice/:slug", to: "cards#show"
end`)
	appFile(t, root, "controller.rb", `class CardsController < ActionController::API
  def show
    record(params[:slug])
    head :no_content
  end
end`)
	dest := filepath.Join(t.TempDir(), "app")
	if err := run([]string{"project", "--partial", "to-go", root, dest}); err != nil {
		t.Fatal(err)
	}
	code := projectFile(t, dest, "handlers.go")
	code = strings.Replace(code, "map[Binding]http.Handler{}", `map[Binding]http.Handler{
  {"GET", "/both/:slug", "cards#show"}: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
    panic("ambiguous handler ran")
  }),
}`, 1)
	code = strings.Replace(code, "[]FlowBinding{}", `[]FlowBinding{
  {Binding{"GET", "/cards/:slug", "cards#show"}, cardHooks()},
  {Binding{"GET", "/missing/:slug", "cards#show"}, flows.Hooks{}},
  {Binding{"GET", "/wrong/:slug", "cards#other"}, cardHooks()},
  {Binding{"GET", "/both/:slug", "cards#show"}, cardHooks()},
  {Binding{"GET", "/twice/:slug", "cards#show"}, cardHooks()},
  {Binding{"GET", "/twice/:slug", "cards#show"}, cardHooks()},
  {Binding{"GET", "/twice/:slug", "cards#show"}, cardHooks()},
}`, 1)
	appFile(t, dest, "handlers.go", code+`
var checked int
var observed string

func cardHooks() flows.Hooks {
	return flows.Hooks{
		Around: func(r *http.Request, _ flows.State, next func() http.HandlerFunc) http.HandlerFunc {
			checked++
			if r.Header.Get("X-Test-Member") != "yes" {
				return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(403) }
			}
			return next()
		},
		WithInputs: map[string]flows.InputHook{
			"controller.rb:3:5": func(_ *http.Request, _ flows.State, in flows.Inputs) flows.Outcome {
				key, ok := in.PathValue("controller.rb:3:12")
				if !ok {
					return flows.Outcome{}
				}
				observed = key
				return flows.Outcome{Choice: "continue"}
			},
		},
	}
}

`)
	projectProcess(t, dest, "go", "build", "-mod=readonly", ".")
	appFile(t, dest, "linked_test.go", bindingCheck)
	projectProcess(t, dest, "go", "test", "-count=1", "-mod=readonly", ".")
}
