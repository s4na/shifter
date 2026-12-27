package main

import (
	"path/filepath"
	"testing"
)

func TestRailsReplyLibraryDoesNotBypassGuards(t *testing.T) {
	root := t.TempDir()
	appFile(t, root, "config/routes.rb", `Rails.application.routes.draw do
  get "notes", to: "notes#show"
end`)
	appFile(t, root, "app/controllers/notes_controller.rb", `class NotesController < ApplicationController
  before_action :known_user
  def show
    return head :forbidden unless member?
    render plain: "private note"
  end
  def next_note
    redirect_to params[:next]
  end
end`)
	lib := filepath.Join(t.TempDir(), "lib")
	if err := run([]string{"responses", "to-go", root, lib}); err == nil {
		t.Fatal("dynamic redirect should prevent strict generation")
	}
	if err := run([]string{"responses", "--partial", "to-go", root, lib}); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "app")
	if err := run([]string{"project", "--partial", "to-go", root, dest}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"responses.go", "responses.json"} {
		if projectFile(t, dest, "parts/responses/"+name) != projectFile(t, lib, name) {
			t.Fatal(name)
		}
	}
	appFile(t, dest, "reply_test.go", `package main
import (
  "net/http/httptest"
  "testing"

  "example.invalid/translated/parts/responses"
)
func TestReplies(t *testing.T) {
  server, err := Handler(nil)
  if err != nil { t.Fatal(err) }
  req := httptest.NewRequest("GET","/notes",nil)
  w := httptest.NewRecorder()
  server.ServeHTTP(w,req)
  if w.Code != 501 || w.Body.Len() != 0 { t.Fatal(w.Code,w.Body.String()) }
  reject, err := responses.Handler("app/controllers/notes_controller.rb:4:12", responses.Options{HeadFormat:"html"})
  if err != nil { t.Fatal(err) }
  show, err := responses.Handler("app/controllers/notes_controller.rb:5:5", responses.Options{})
  if err != nil { t.Fatal(err) }
  for _, tc := range []struct{ member bool; status int; body string }{
    {false,403,""}, {true,200,"private note"},
  } {
    w = httptest.NewRecorder()
    if tc.member { show(w,req) } else { reject(w,req) }
    if w.Code != tc.status || w.Body.String() != tc.body { t.Fatal(w.Code,w.Body.String()) }
  }
}`)
	projectProcess(t, dest, "go", "test", "-mod=readonly", "./...")
}
