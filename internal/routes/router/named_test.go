package router

import (
	"reflect"
	"testing"
)

func TestNamedPathsFromSimpleRailsRoutes(t *testing.T) {
	root := railsFixture(t, `Rails.application.routes.draw do
  root "home#index"
  get "/notes", to: "notes#index", as: :journal
  namespace :admin do
    resources :cards, only: :show, param: :code
  end
  get "/other", to: "home#other", as: :other
  direct(:other) { raise "never call dynamic helpers" }
  get "/:a/books/:b", to: "books#show", as: :book
  get "/cards/*rest", to: "cards#trail", as: :trail
  get "/info", to: "home#info", as: :info, defaults: {format: :json}
  get "/restricted", to: "home#restricted", as: :restricted, constraints: {format: :json}
end`)
	r, err := InspectRegistry("to-go", root)
	want := map[string]string{"root": "/", "journal": "/notes", "admin_card": "/admin/cards/:code"}
	if err != nil || len(r.Routes) != 8 || len(r.Issues) != 0 || !reflect.DeepEqual(r.NamedPaths, want) {
		t.Fatal(err, r)
	}
	ordinary, err := Inspect("to-go", root, "")
	if err != nil || !reflect.DeepEqual(ordinary, r.Report) {
		t.Fatal(err, ordinary)
	}
}

func TestUnknownDirectHelperBlocksNamedPathsOnly(t *testing.T) {
	root := railsFixture(t, `Rails.application.routes.draw do
  get "/notes", to: "notes#index", as: :journal
  direct(dynamic_name) { raise "never evaluate the source" }
end`)
	r, err := InspectRegistry("to-go", root)
	if err != nil || len(r.Routes) != 1 || len(r.NamedPaths) != 0 {
		t.Fatal(err, r)
	}
}

func TestURLGenerationOptionsCannotStandForPathSegments(t *testing.T) {
	root := railsFixture(t, `Rails.application.routes.draw do
  get "/one/:anchor", to: "cards#show", as: :one
  get "/two/:host", to: "cards#show", as: :two
  get "/three/:path_params", to: "cards#show", as: :three
  get "/four/:_recall", to: "cards#show", as: :four
  get "/anchor/:id", to: "cards#show", as: :regular
end`)
	r, err := InspectRegistry("to-go", root)
	if err != nil || len(r.Routes) != 5 || len(r.Issues) != 0 ||
		!reflect.DeepEqual(r.NamedPaths, map[string]string{"regular": "/anchor/:id"}) {
		t.Fatal(err, r)
	}
}

func TestConditionalDirectHelperDoesNotBecomeAStaticURL(t *testing.T) {
	root := railsFixture(t, `Rails.application.routes.draw do
  get "/one", to: "notes#index", as: :one
  get "/two", to: "cards#index", as: :two
  direct(:one) { "/changed" } if feature_enabled?
end`)
	r, err := InspectRegistry("to-go", root)
	if err != nil || len(r.Routes) != 2 || len(r.Issues) != 1 || !reflect.DeepEqual(r.NamedPaths, map[string]string{"two": "/two"}) {
		t.Fatal(err, r)
	}
}
