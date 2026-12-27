package main

import (
	_ "embed"
	"testing"
)

//go:embed testdata/rails_tail_test.go
var tailProbe string

func TestRailsTerminalCalls(t *testing.T) {
	root := t.TempDir()
	appFile(t, root, "config/routes.rb", `Rails.application.routes.draw do
  get "/preview", to: "badges#preview"
  get "/day", to: "badges#day"
  get "/night", to: "badges#night"
end`)
	appFile(t, root, "controller.rb", `class BadgesController < ActionController::API
  before_action :gate
  def preview
    EVENTS << "preview"
    return head(:no_content) unless request.get_header("HTTP_X_OPEN") == "yes"
    self.summary
  end
  def day; paint(true); end
  def night; paint(false); end
  def summary
    EVENTS << "summary"
    render json: @sample
  end
  private
  def paint(bright)
    EVENTS << "paint"
    render json: { bright: }, status: :created
  end
  def gate
    EVENTS << "gate"
    return head(:forbidden) if request.headers["X-Role"] == "guest"
    @sample = [7]
  end
end`)
	compareInputHooks(t, root, tailProbe, `
rows = %w[preview day night].product(%w[GET HEAD], %w[member guest], %w[yes no]).map do |action, verb, role, open|
  EVENTS.clear
  res = client.request(verb, "/#{action}", "HTTP_X_ROLE"=>role, "HTTP_X_OPEN"=>open, "HTTP_HOST"=>"127.0.0.1")
  {action:, verb:, role:, open:, status: res.status, type: res["Content-Type"].to_s, body: res.body, events: EVENTS.dup}
end
`)
}
