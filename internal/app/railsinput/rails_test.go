package railsinput

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/railsinput/catalog"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/records"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/router"
)

func railsActionFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, source := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestRailsActionRelations(t *testing.T) {
	root := railsActionFiles(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  namespace :catalog do
    get "/:rack/:available/items", to: "items#index"
    get "/items/:id", to: "items#show"
    get "/codes/:code", to: "items#lookup"
    get "/latest/:code", to: "items#latest"
  end
end`,
		"db/schema.rb": `ActiveRecord::Schema.define do
  create_table "items" do |t|
    t.string "rack", null: false
    t.string "code"
    t.boolean "available", null: false
    t.float "weight"
  end
end`,
		"app/models/application_record.rb": `class ApplicationRecord < ActiveRecord::Base
  primary_abstract_class
end`,
		"app/models/item.rb": `class Item < ApplicationRecord
  scope :matching, ->(shelf, flag) { where(available: flag, rack: shelf).order(id: :desc) }
end`,
		"app/controllers/application_controller.rb": `class ApplicationController < ActionController::API
end`,
		"app/controllers/catalog/items_controller.rb": `module Catalog
  class ItemsController < ApplicationController
    def index
      @items = Item.matching(params[:rack], params["available"]).limit(10)
      render json: @items, only: [:code, :id]
    end

    def show
      item = Item.find_by(id: params[:id])
      if item
        render json: item
      else
        head :not_found
      end
    end

    def lookup
      render json: Item.where(available: true, weight: nil).order(:id).find_by(code: params[:code]), except: :rack
    end

    def latest
      render json: Item.where.not(code: nil).where("code >= ?", params[:code]).order("LOWER(code) DESC").offset(2).first, only: :id
    end
  end
end`,
	})
	registered, err := router.InspectRegistry("to-go", root)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Inspect(root, registered)
	if err != nil || len(p.Issues) != 0 || len(p.Endpoints) != 4 {
		t.Fatal(err, p)
	}
	index, show, lookup := p.Endpoints[0], p.Endpoints[1], p.Endpoints[2]
	if index.Kind != "list" || index.SQL != "SELECT [id], [code] FROM [items] WHERE [available] = ? AND [rack] = ? ORDER BY [id] DESC LIMIT 10" ||
		!reflect.DeepEqual(index.Args, []endpoint.Param{{Name: "available", Kind: "rails_boolean"}, {Name: "rack", Kind: "string"}}) ||
		!reflect.DeepEqual(index.Fields, []endpoint.Field{{Name: "id", Kind: "integer"}, {Name: "code", Kind: "string", Nullable: true}}) {
		t.Fatal(index)
	}
	if show.Kind != "one" || show.MissingStatus != 404 || show.Missing != nil ||
		!reflect.DeepEqual(show.Args, []endpoint.Param{{Name: "id", Kind: "rails_integer"}}) ||
		!reflect.DeepEqual(show.Fields, []endpoint.Field{{Name: "id", Kind: "integer"}, {Name: "rack", Kind: "string"}, {Name: "code", Kind: "string", Nullable: true}, {Name: "available", Kind: "boolean"}, {Name: "weight", Kind: "float", Nullable: true}}) {
		t.Fatal(show)
	}
	if lookup.Kind != "one" || lookup.MissingStatus != 200 || lookup.Missing != nil ||
		lookup.SQL != "SELECT [id], [code], [available], [weight] FROM [items] WHERE [available] = 1 AND [weight] IS NULL AND [code] = ? ORDER BY [id] ASC LIMIT 1" {
		t.Fatal(lookup)
	}
	if latest := p.Endpoints[3]; latest.Kind != "one" || latest.SQL != "SELECT [id] FROM [items] WHERE NOT ([code] IS NULL) AND [code] >= ? ORDER BY LOWER([code]) DESC LIMIT 1 OFFSET 2" {
		t.Fatal(latest)
	}
}

func TestRailsActionLiteralResponses(t *testing.T) {
	root := railsActionFiles(t, map[string]string{
		"controller.rb": `class NotesController < ActionController::API
  def index
    render json: {labels: [:blue, nil, true, 9007199254740993]}, status: :accepted
  end
  def greeting
    render plain: "こんにちは"
  end
  def raw
    render json: '{"ok":true}'
  end
  def blank
    head :no_content
  end
end`,
	})
	t.Setenv("RUBYOPT", "-rmissing_startup_file")
	in := catalog.Input{}
	for _, action := range []string{"index", "greeting", "raw", "blank"} {
		in.Routes.Routes = append(in.Routes.Routes, routes.Route{Method: "GET", Target: "notes#" + action, Path: "/" + action})
	}
	report, err := readActions(root, in)
	if err != nil || len(report.Issues) != 0 || len(report.Endpoints) != 4 {
		t.Fatal(err, report)
	}
	want := []endpoint.Spec{
		{Kind: "json", Status: 202, ContentType: "application/json; charset=utf-8", Body: map[string]any{"labels": []any{"blue", nil, true, json.Number("9007199254740993")}}},
		{Kind: "text", Status: 200, Body: "こんにちは"},
		{Kind: "text", Status: 200, Body: `{"ok":true}`, ContentType: "application/json; charset=utf-8"},
		{Kind: "empty", Status: 204},
	}
	for i := range want {
		want[i].Route = in.Routes.Routes[i]
	}
	if !reflect.DeepEqual(report.Endpoints, want) {
		t.Fatalf("got %+v, want %+v", report.Endpoints, want)
	}
}

func TestRailsActionUnknownBehavior(t *testing.T) {
	root := railsActionFiles(t, map[string]string{
		"app/controllers/application_controller.rb": `class ApplicationController < ActionController::API
  before_action :authenticate
end`,
		"app/controllers/stores_controller.rb": `class StoresController < ApplicationController
  def index
    render json: []
  end
end`,
		"app/controllers/posts_controller.rb": `class PostsController < ActionController::API
  def index
    render json: Post.all
  end
  def show
    raise "must never run"
    render json: []
  end
  def hidden
    render json: { data: "ok" } if authenticated?
  end
  def runtime
    render json: { now: Time.now }
  end
  def wrong
    render plain: "bad", status: :made_up
  end
  def unsafe
    render json: Item.find_by(id: params[:query])
  end
  def unknown
    render json: Item.order(params[:id])
  end
  def projection
    render json: Item.all, only: [:secret]
  end
  def invalid_bind
    render json: Item.bad(params[:id])
  end
  def wrong_receiver
    render json: Item.where(id: other.params[:id])
  end
  def rebound
    params = Item.where(id: params[:id])
    render json: params
  end
  def excluded
    render json: Item.where.not(id: params[:id])
  end
  def safe
    render json: []
  end
end`,
		"app/models/post.rb": `class Post < ActiveRecord::Base
  default_scope { where(hidden: false) }
end`,
		"app/models/item.rb": `class Item < ActiveRecord::Base
  scope :bad, ->(key) { where(id: unsafe.key) }
end`,
		"app/controllers/keys_controller.rb": `class KeysController < ActionController::API
  def index
    render json: []
  end
end`,
		"app/controllers/extra.rb": `if active?
  class ::KeysController
    before_action :authenticate
  end
end`,
	})
	in := catalog.Input{}
	// An earlier scope report cannot justify accepting a changed method body.
	in.Queries.Queries = []queries.Query{{Name: "item_bad", File: "app/models/item.rb", Line: 2}}
	for _, table := range []string{"items", "posts"} {
		in.Records.Tables = append(in.Records.Tables, records.Table{Name: table, Key: "id", Columns: []records.Column{{Name: "id", Kind: "integer"}}})
	}
	for i, target := range []string{
		"stores#index", "posts#index", "posts#show", "posts#hidden", "posts#runtime", "posts#wrong",
		"posts#unsafe", "posts#unknown", "posts#projection", "missing#index", "posts#invalid_bind",
		"posts#wrong_receiver", "posts#rebound", "posts#excluded", "keys#index", "posts#safe",
	} {
		in.Routes.Routes = append(in.Routes.Routes, routes.Route{Method: "GET", Target: target, Path: "/posts/:id", File: "config/routes.rb", Line: i + 1})
	}
	report, err := readActions(root, in)
	if err != nil || len(report.Issues) != len(in.Routes.Routes)-1 || len(report.Endpoints) != 1 || report.Endpoints[0].Route.Target != "posts#safe" {
		t.Fatal(err, report)
	}
	for _, issue := range report.Issues {
		if issue.File == "" || issue.Line < 1 || issue.Reason == "" {
			t.Fatal(issue)
		}
	}
}

func TestRailsActionInputErrors(t *testing.T) {
	root := railsActionFiles(t, map[string]string{"app/controllers/broken.rb": "class Broken <"})
	if _, err := readActions(root, catalog.Input{}); err == nil {
		t.Fatal("accepted invalid syntax")
	}
	other := t.TempDir()
	if err := os.Symlink(filepath.Join(root, "app/controllers/broken.rb"), filepath.Join(other, "controller.rb")); err != nil {
		t.Fatal(err)
	}
	if _, err := readActions(other, catalog.Input{}); err == nil {
		t.Fatal("accepted symlink")
	}
}
