package main

import (
	_ "embed"
	"path/filepath"
	"testing"
)

//go:embed testdata/rails_redirects_test.go
var redirectProbe string

// Only this synthetic Rails fixture runs. Its named helpers use standard
// Action Dispatch routing with no custom defaults or mount point.
func TestRailsNamedRedirects(t *testing.T) {
	root := t.TempDir()
	appFile(t, root, "config/routes.rb", `Rails.application.routes.draw do
  get "/notes", to: "notes#index", as: :journal
  get "/cards/:id/edit", to: "notes#show", as: :edit_card
  get "/go/static", to: "notes#static"
  get "/go/absolute", to: "notes#absolute"
  get "/go/code", to: "notes#code"
  get "/go/identifier", to: "notes#identifier"
end`)
	appFile(t, root, "controller.rb", `class NotesController < ActionController::Base
  before_action :load_card
  def static
    redirect_to journal_path
  end
  def absolute
    redirect_to self.journal_url
  end
  def code
    redirect_to edit_card_path(@code), status: :see_other
  end
  def identifier
    redirect_to self.edit_card_url(@id)
  end
  private
  def load_card
    @code = "alpha_2-9"
    @id = 35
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
  config.action_dispatch.show_exceptions = :none
  config.eager_load = false
  config.logger = Logger.new(File::NULL)
  config.secret_key_base = SecureRandom.hex(64)
end
Rails.application.initialize!
require_relative "controller"
client = Rack::MockRequest.new(Rails.application)
rows = %w[static absolute code identifier].product(%w[GET HEAD],%w[text/html application/json text/plain]).map do |action, method, media|
  res = client.request(method,"/go/#{action}?a=1","HTTP_ACCEPT"=>media,"HTTP_HOST"=>"127.0.0.1")
  {action:, method:, media:, status: res.status, location: res["Location"], content: res["Content-Type"], body: res.body}
end
File.write(ARGV.fetch(0), JSON.generate(rows))
`, filepath.Join(dest, "expected.json"))
	appFile(t, dest, "probe_test.go", redirectProbe)
	projectProcess(t, dest, "go", "test", "-count=1", "-mod=readonly", "./...")
}
