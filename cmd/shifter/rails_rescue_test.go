package main

import (
	_ "embed"
	"testing"
)

//go:embed testdata/rails_rescue_test.go
var rescueProbe string

func TestRailsMethodRescue(t *testing.T) {
	root := t.TempDir()
	appFile(t, root, "config/routes.rb", `Rails.application.routes.draw do
  get "/notes/:code", to: "notes#show"
end`)
	appFile(t, root, "controller.rb", `class NotesController < ActionController::API
  before_action :authorize
  def show
    if loading?
      lookup(params[:code])
    end
    head :no_content
  rescue Missing, Deleted => problem
    notice(problem)
    render plain: "missing", status: 404
  rescue Busy
    render plain: "busy", status: 503
  end
  private
  def authorize
    EVENTS << "authorize"
    head :forbidden unless request.headers["X-Role"] == "member"
  end
  def loading?
    EVENTS << "check"
    params[:code] != "skip"
  end
  def lookup(code)
    EVENTS << code
    raise Missing, code if code == "missing"
    raise Deleted, code if code == "deleted"
    raise Busy if code == "busy"
  end
  def notice(problem)
    EVENTS << ("notice " + problem.message)
  end
end
class Missing < StandardError; end
class Deleted < StandardError; end
class Busy < StandardError; end`)
	compareInputHooks(t, root, rescueProbe, `
rows = %w[member guest].product(%w[found skip missing deleted busy]).map do |role, code|
  EVENTS.clear
  res = client.get("/notes/" + code, "HTTP_X_ROLE"=>role, "HTTP_HOST"=>"127.0.0.1")
  {code:, role:, status: res.status, type: res["Content-Type"].to_s, body: res.body, events: EVENTS.dup}
end
`)
}
