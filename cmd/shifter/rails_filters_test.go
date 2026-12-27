package main

import (
	_ "embed"
	"path/filepath"
	"testing"
)

//go:embed testdata/rails_filters_test.go
var filterProbe string

//go:embed testdata/rails_path_values_test.go
var pathProbe string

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
	compareInputHooks(t, root, filterProbe, `
data = [{note: {title: "title", hidden: "no"}, tag: "public"}, {note: {title: false}}, {note: {hidden: "no"}}, {}]
rows = %w[viewer editor].product(data).map do |role, fields|
  EVENTS.clear
  body = JSON.generate(fields)
  res = client.post("/notes", input: body, "CONTENT_TYPE"=>"application/json",
                    "HTTP_X_ROLE"=>role, "HTTP_HOST"=>"127.0.0.1")
  {role:, body:, status: res.status, events: EVENTS.dup}
end
`)
}

func TestRailsFlowPathValues(t *testing.T) {
	root := t.TempDir()
	appFile(t, root, "config/routes.rb", `Rails.application.routes.draw do
  post "/notes/:id", to: "notes#create"
  post "/items/:id", to: "notes#create"
end`)
	appFile(t, root, "controller.rb", `class NotesController < ActionController::API
  wrap_parameters false
  def create
    save(params[:id], params.expect(note: [:title]))
    head :no_content
  end
  private
  def save(id, value); EVENTS << id << value.to_h; end
end`)
	compareInputHooks(t, root, pathProbe, `
body = JSON.generate(id: "body", note: {title: "title", hidden: "unused"})
rows = %w[notes items].product(%w[42 003 a+b a%2Fb %E7%A9%BA a%20b]).map do |prefix, segment|
  EVENTS.clear
  path = "/#{prefix}/#{segment}?id=query"
  res = client.post(path, input: body, "CONTENT_TYPE"=>"application/json", "HTTP_HOST"=>"127.0.0.1")
  {path:, body:, status: res.status, events: EVENTS.dup}
end
`)
}

// Only the synthetic controllers in the tests run in the test application.
func compareInputHooks(t *testing.T, root, probe, requests string) {
	t.Helper()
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
  config.action_dispatch.show_exceptions = :none
  config.eager_load = false
  config.logger = Logger.new(File::NULL)
  config.secret_key_base = SecureRandom.hex(64)
end
EVENTS = []
Rails.application.initialize!
require_relative "controller"
client = Rack::MockRequest.new(Rails.application)
`+requests+`
File.write(ARGV.fetch(0), JSON.generate(rows))
`, filepath.Join(dest, "expected.json"))
	appFile(t, dest, "probe_test.go", probe)
	projectProcess(t, dest, "go", "test", "-count=1", "-mod=readonly", "./...")
}
