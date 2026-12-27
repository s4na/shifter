package main

import (
	_ "embed"
	"testing"
)

//go:embed testdata/rails_flash_test.go
var flashProbe string

func TestRailsFlashRedirects(t *testing.T) {
	root := t.TempDir()
	appFile(t, root, "config/routes.rb", `Rails.application.routes.draw do
  get "/notes", to: "notes#read", as: :journal
  get "/cards/:id/edit", to: "notes#read", as: :edit_card
  get "/save", to: "notes#save"
end`)
	appFile(t, root, "controller.rb", `class NotesController < ActionController::Base
  before_action :authorize, only: :save
  def save
    if accepted?
      redirect_to journal_path, notice: "Saved."
    else
      redirect_to edit_card_path(@code), alert: "Try again.", status: :see_other
    end
  end
  def read
    render json: flash.to_hash
  end
  private
  def accepted?
    params[:ok] == "yes"
  end
  def authorize
    @code = "A7"
    head :forbidden unless request.headers["X-Role"] == "member"
  end
end`)
	compareInputHooks(t, root, flashProbe, `
rows = %w[member guest].product(%w[GET HEAD], %w[yes no]).map do |role, verb, ok|
  host = { "HTTP_HOST"=>"127.0.0.1" }
  res = client.request(verb, "/save?ok="+ok, host.merge("HTTP_X_ROLE"=>role))
  cookie = Array(res["Set-Cookie"]).first.to_s.split(";").first
  following = client.get("/notes", host.merge("HTTP_COOKIE"=>cookie.to_s))
  cookie = Array(following["Set-Cookie"]).first.to_s.split(";").first || cookie
  last = client.get("/notes", host.merge("HTTP_COOKIE"=>cookie.to_s))
  raise "stale message" unless JSON.parse(last.body) == {}
  {role:, verb:, ok:, status: res.status, location: res["Location"], type: res["Content-Type"],
   body: res.body, message: JSON.parse(following.body)}
end
`)
}
