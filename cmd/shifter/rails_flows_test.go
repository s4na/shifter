package main

import (
	_ "embed"
	"path/filepath"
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
end`)
	appFile(t, root, "controller.rb", `class SamplesController < ActionController::Base
  before_action :check_user
  def show
    return head :forbidden unless member?
    mark!
    respond_to do |format|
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
  config.eager_load = false
  config.logger = Logger.new(File::NULL)
  config.secret_key_base = SecureRandom.hex(64)
end
EVENTS = []
require_relative "controller"
Rails.application.initialize!
client = Rack::MockRequest.new(Rails.application)
matrix = %w[preview copy].product(%w[anonymous visitor member], %w[html json text])
rows = matrix.map do |path, role, format|
  EVENTS.clear
  media = {"html"=>"text/html", "json"=>"application/json", "text"=>"text/plain"}.fetch(format)
  res = client.get("/#{path}?role=#{role}", "HTTP_ACCEPT"=>media, "HTTP_HOST"=>"127.0.0.1")
  {path: "/#{path}", role:, format:, status: res.status, media: res["Content-Type"].to_s,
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
	projectFile(t, dest, "parts/flows/flows.go")
	projectProcess(t, dest, "go", "build", "-mod=readonly", "./...")
}
