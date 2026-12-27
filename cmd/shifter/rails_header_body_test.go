package main

import (
	_ "embed"
	"testing"
)

//go:embed testdata/rails_header_body_test.go
var headerBodyProbe string

func TestRailsCustomHeaderBody(t *testing.T) {
	root := t.TempDir()
	appFile(t, root, "config/routes.rb", `Rails.application.routes.draw do
  get "/tone", to: "lights#tone"
end`)
	appFile(t, root, "controller.rb", `class LightsController < ActionController::API
  before_action :gate
  def tone
    color, version = palette
    EVENTS << color
    response.set_header("X-Palette-Revision", version)
    render json: { color: }, status: :accepted
  end
  private
  def gate
    EVENTS << "gate"
    head :forbidden if request.get_header("HTTP_X_ROLE") == "guest"
  end
  def palette
    EVENTS << "palette"
    request.get_header("HTTP_X_PHASE") == "sun" ? ["blue", "v3"] : ["red", "v5"]
  end
end`)
	compareInputHooks(t, root, headerBodyProbe, `
rows = %w[sun moon].product(%w[GET HEAD], %w[member guest]).map do |phase, verb, role|
  EVENTS.clear
  res = client.request(verb, "/tone", "HTTP_X_ROLE"=>role, "HTTP_X_PHASE"=>phase, "HTTP_HOST"=>"127.0.0.1")
  {phase:, verb:, role:, status: res.status, type: res["Content-Type"].to_s, body: res.body,
   revision: res["X-Palette-Revision"].to_s, events: EVENTS.dup}
end
`)
}
