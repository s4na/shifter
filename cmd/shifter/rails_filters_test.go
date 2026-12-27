package main

import (
	_ "embed"
	"path/filepath"
	"testing"
)

//go:embed testdata/rails_filters_test.go
var filterProbe string

// Run only the hand-written fixture. The two request filters must stay
// on opposite sides of the first application operation.
func TestRailsFlowParameterFilters(t *testing.T) {
	root := t.TempDir()
	appFile(t, root, "config/routes.rb", `Rails.application.routes.draw do
  post "notes", to: "notes#create"
end`)
	appFile(t, root, "controller.rb", `class NotesController < ActionController::API
  before_action :authorize
  wrap_parameters false
  def create
    save(checked)
    mark(params.permit(:tag))
    head :no_content
  end
  private
  def checked
    params.expect(note: [:title])
  end
  def authorize
    EVENTS << "check"
    head :forbidden unless request.headers["X-Role"] == "editor"
  end
  def save(value); EVENTS << value.to_h; end
  def mark(value); EVENTS << value.to_h; end
  rescue_from(ActionController::ParameterMissing) { head :bad_request }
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
data = [{note: {title: "title", hidden: "no"}, tag: "public"}, {note: {title: false}}, {note: {hidden: "no"}}, {}]
rows = %w[viewer editor].product(data).map do |role, fields|
  EVENTS.clear
  body = JSON.generate(fields)
  res = client.post("/notes", input: body, "CONTENT_TYPE"=>"application/json",
                    "HTTP_X_ROLE"=>role, "HTTP_HOST"=>"127.0.0.1")
  {role:, body:, status: res.status, events: EVENTS.dup}
end
File.write(ARGV.fetch(0), JSON.generate(rows))
`, filepath.Join(dest, "expected.json"))
	appFile(t, dest, "probe_test.go", filterProbe)
	projectProcess(t, dest, "go", "test", "-count=1", "-mod=readonly", "./...")
}
