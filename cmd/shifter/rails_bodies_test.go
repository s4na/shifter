package main

import (
	_ "embed"
	"testing"
)

//go:embed testdata/rails_bodies_test.go
var bodyProbe string

func TestRailsDynamicResponseBodies(t *testing.T) {
	root := t.TempDir()
	appFile(t, root, "config/routes.rb", `Rails.application.routes.draw do
  get "/show/:id", to: "notes#show"
  get "/text/:id", to: "notes#text"
  post "/checked", to: "notes#checked"
end`)
	appFile(t, root, "controller.rb", `class NotesController < ActionController::API
  before_action :authorize
  def show
    render json: { id: params[:id] }, status: :accepted
  end
  def text
    render plain: params[:id], status: :created
  end
  def checked
    render json: params.permit(:title)
  end
  private
  def authorize
    head :forbidden unless request.headers["X-Role"] == "member"
  end
end`)
	compareInputHooks(t, root, bodyProbe, `
rows = %w[show text].product(%w[GET HEAD], %w[member guest], %w[42 a+b %E7%A9%BA]).map do |action, verb, role, value|
  path = "/#{action}/#{value}?id=query"
  res = client.request(verb, path, "HTTP_X_ROLE"=>role, "HTTP_HOST"=>"127.0.0.1")
  {action:, verb:, role:, path:, status: res.status, type: res["Content-Type"].to_s, body: res.body}
end
%w[member guest].each do |role|
  data = JSON.generate(title: "Day", hidden: 1)
  res = client.post("/checked", input: data, "CONTENT_TYPE"=>"application/json", "HTTP_X_ROLE"=>role, "HTTP_HOST"=>"127.0.0.1")
  rows << {action: "checked", verb: "POST", role:, path: "/checked", data:, status: res.status, type: res["Content-Type"].to_s, body: res.body}
end
`)
}
