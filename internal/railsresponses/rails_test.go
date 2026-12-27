package railsresponses

import (
	_ "embed"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func controllerSource(t *testing.T, text string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "controller.rb"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRailsStaticResponsesInsideGuards(t *testing.T) {
	dir := controllerSource(t, `raise "do not load this file"
module Pages
  class TilesController < ApplicationController
    before_action :authorize
    def show
      return head :forbidden unless allowed?
      respond_to do |reply|
        reply.json { render json: { "ok" => true, values: [1,nil,:item] } }
        reply.html { redirect_to "/next-page" }
      end
    end
    def helper; head 201; end
    private :helper
    private
    def authorize; head 403; end
  end
end`)
	r, err := Inspect(dir)
	if err != nil || len(r.Responses) != 3 || len(r.Issues) != 0 {
		t.Fatal(err, r)
	}
	for i, v := range r.Responses {
		if v.Controller != "Pages::TilesController" || v.Action != "show" || v.Status != []int{403, 200, 302}[i] {
			t.Fatal(v)
		}
	}
	if r.Responses[0].Key != "controller.rb:6:14" || r.Responses[1].Value != `{"ok":true,"values":[1,null,"item"]}` {
		t.Fatal(r)
	}
}

func TestRailsRespondToRequiresTheControllerReceiver(t *testing.T) {
	dir := controllerSource(t, `class TilesController < ActionController::Base
  def show
    alternate.respond_to { |f| f.json { head :not_found } }
    self.respond_to { |f| f.json { self.head :ok } }
  end
end
class OtherController < ActionController::Base
  def respond_to; end
  def show
    self.respond_to { |f| f.json { head :ok } }
  end
end`)
	r, err := Inspect(dir)
	if err != nil || len(r.Responses) != 1 || r.Responses[0].Controller != "TilesController" ||
		r.Responses[0].Status != 200 || len(r.Issues) != 1 || r.Issues[0].Controller != "OtherController" {
		t.Fatal(err, r)
	}
}

func TestRailsResolvesFinalVisibilityOfDirectActions(t *testing.T) {
	dir := controllerSource(t, `class TilesController < ApplicationController
  private
  public def first; head 200; end
  def second; head 201; end
  def third; head 202; end
  public :second, "third"
  protected :third
  def hidden; head 203; end
  protected def later; head 204; end
  public :later
  def self.other; head 205; end
end`)
	r, err := Inspect(dir)
	if err != nil || len(r.Responses) != 3 || len(r.Issues) != 0 {
		t.Fatal(err, r)
	}
	for i, action := range []string{"first", "second", "later"} {
		if r.Responses[i].Action != action {
			t.Fatal(r)
		}
	}
}

func TestRailsKeepsCallbacksAndOtherReceiversOutOfActions(t *testing.T) {
	dir := controllerSource(t, `class TilesController < ApplicationController
  before_action { head :forbidden }
  def show
    helper.instance_exec { head :bad_request }
    alternate.render plain: "elsewhere"
    head :unprocessable_entity
  end
end
class OtherController < ApplicationController
  def show; head :ok; end
  private def head(status); custom(status); end
end`)
	r, err := Inspect(dir)
	if err != nil || len(r.Responses) != 1 || r.Responses[0].Status != 422 ||
		len(r.Issues) != 1 || r.Issues[0].Controller != "OtherController" {
		t.Fatal(err, r)
	}
}

func TestRailsRejectsAliasedOrRemovedResponseMethods(t *testing.T) {
	dir := controllerSource(t, `class TilesController < ApplicationController
  def custom_head(code); render plain: "custom"; end
  alias head custom_head
  def show; head 200; end
end
class NotesController < ApplicationController
  def show; render plain: "note"; end
  undef render
end`)
	r, err := Inspect(dir)
	if err != nil || len(r.Responses) != 0 || len(r.Issues) != 2 {
		t.Fatal(err, r)
	}
}

func TestRailsChecksAllDeclarationsBeforeExtractingReplies(t *testing.T) {
	dir := controllerSource(t, `module Pages
  class TilesController < ApplicationController
    def show; head 200; end
  end
end
class LabelsController < BaseController
  def create; head 201; end
end
class NotesController < ApplicationController
  self.include LocalReplies
  def show; render plain: "fixed"; end
end
class ItemsController < ApplicationController
  self.prepend LocalReplies
  def show; render plain: "fixed"; end
end
class ReadyController < ApplicationController
  def show; head 204; end
end`)
	other := filepath.Join(dir, "app", "controllers")
	if err := os.MkdirAll(other, 0700); err != nil {
		t.Fatal(err)
	}
	err := os.WriteFile(filepath.Join(other, "overrides.rb"), []byte(`class Pages::TilesController
  def head(status); render plain: "custom"; end
end
class BaseController < ApplicationController
  def head(status); render plain: "custom"; end
end
module LocalReplies
  def render(**options); super; end
end`), 0600)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Inspect(dir)
	if err != nil || len(r.Responses) != 1 || r.Responses[0].Controller != "ReadyController" || len(r.Issues) != 5 {
		t.Fatal(err, r)
	}
	if _, err := Generate(r, false); err == nil {
		t.Fatal("strict generation accepted a reopened controller")
	}
}

func TestRailsReportsUnknownDeclarationsBeforePartialUse(t *testing.T) {
	dir := controllerSource(t, `class ParentController < ApplicationController
  configure_display
end
class NotesController < ParentController
  def show; head 200; end
  def edit; head 201; end
end`)
	r, err := Inspect(dir)
	if err != nil || len(r.Responses) != 2 || !r.Responses[0].ReviewDeclarations || !r.Responses[1].ReviewDeclarations ||
		len(r.Issues) != 1 || r.Issues[0].Line != 2 || r.Issues[0].Controller != "NotesController" {
		t.Fatal(err, r)
	}
	if _, err := Generate(r, true); err != nil {
		t.Fatal(err)
	}
	r.Issues = nil
	if _, err := Generate(r, false); err == nil {
		t.Fatal("generated unreviewed replies in strict mode")
	}
}

func TestRailsReportsUnsupportedValuesAndDestinations(t *testing.T) {
	dir := controllerSource(t, `class TilesController < ApplicationController
  def show
    render plain: "Hi #{name}"
    render json: { user: current_user }
    render json: {}, status: 204
    render json: {}, location: path
    head status
    head :unknown
    redirect_to params[:next]
    redirect_to "//example.invalid"
    redirect_to "/%2fexample.invalid"
    redirect_to "/a/../b"
    redirect_to "/ok", alert: "cannot skip"
    redirect_to "/ok", status: 200
    render plain: "\xff"
    head :no_content
  end
end`)
	r, err := Inspect(dir)
	if err != nil || len(r.Issues) != 13 || len(r.Responses) != 1 || r.Responses[0].Status != 204 {
		t.Fatal(err, r)
	}
	for _, issue := range r.Issues {
		if issue.File != "controller.rb" || issue.Line < 3 || issue.Column != 5 || issue.Reason == "" {
			t.Fatal(issue)
		}
	}
	if _, err := Generate(r, false); err == nil {
		t.Fatal("expected strict generation to fail")
	}
	if _, err := Generate(r, true); err != nil {
		t.Fatal(err)
	}
	r.Responses[0].Kind, r.Responses[0].Status, r.Responses[0].Value = "redirect", 302, "//example.invalid"
	if _, err := Generate(r, true); err == nil {
		t.Fatal("accepted a modified report with an external destination")
	}
}

//go:embed testdata/replies_test.go
var replyProbe []byte

// Run only this synthetic application. Discovery above never loads a controller.
func TestGoMatchesRailsReplies(t *testing.T) {
	dir := controllerSource(t, `class TilesController < ActionController::API
  def deny; head :forbidden; end
  def empty; head :no_content; end
  def plain; render plain: "sample\n", status: :created; end
  def object; render json: { ok: true, name: "<tile>", value: nil }; end
  def raw; render json: '{"value":1}'; end
  def move; redirect_to "/next/page", status: :see_other; end
end`)
	r, err := Inspect(dir)
	if err != nil || len(r.Responses) != 6 || len(r.Issues) != 0 {
		t.Fatal(err, r)
	}
	files, err := Generate(r, false)
	if err != nil {
		t.Fatal(err)
	}
	files["probe_test.go"] = replyProbe
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, cmd := range []*exec.Cmd{
		exec.CommandContext(t.Context(), "ruby", "-e", observeReplies),
		exec.CommandContext(t.Context(), "go", "test", "-count=1", "responses.go", "probe_test.go"),
	} {
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "RAILS_ENV=test")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
}

const observeReplies = `
require "rails"
require "action_controller/railtie"
class Example < Rails::Application
  config.root = Dir.pwd
  config.eager_load = false
  config.logger = Logger.new(File::NULL)
  config.secret_key_base = SecureRandom.hex(64)
  config.load_defaults 8.1
end
Rails.application.initialize!
require_relative "controller"
actions = %w[deny empty plain object raw move]
Rails.application.routes.draw { actions.each { |a| get "/#{a}", to: "tiles##{a}" } }
client = Rack::MockRequest.new(Rails.application)
results = actions.product(%w[GET HEAD], %w[text/html application/json text/plain]).map do |action, method, media|
  res = client.request(method, "/#{action}", "HTTP_ACCEPT" => media, "HTTP_HOST" => "127.0.0.1")
  [action, method, media, res.status, res["Content-Type"].to_s, res["Location"].to_s, res.body]
end
File.write("expected.json", JSON.generate(results))
`
