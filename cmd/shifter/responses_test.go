package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestResponsesStayDetachedUntilBound(t *testing.T) {
	root := t.TempDir()
	appFile(t, root, "entry.go", `package web
import "net/http"
func checked(w http.ResponseWriter, r *http.Request) {
 if !allowed(r){ http.Error(w,"blocked",403); return }
 render(w,r)
}
func routes(){http.HandleFunc("GET /private",checked)}`)
	library := filepath.Join(t.TempDir(), "rack")
	if err := run([]string{"responses", "to-go", root, library}); err == nil {
		t.Fatal("accepted a Go package as Rails controller input")
	}
	if err := run([]string{"responses", "to-rails", root, library}); err == nil {
		t.Fatal("accepted a dynamic terminal response without review")
	}
	if err := run([]string{"responses", "--partial", "to-rails", root, library}); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "rails")
	if err := run([]string{"project", "--partial", "to-rails", root, dest}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(projectFile(t, dest, "Gemfile"), "activerecord") {
		t.Fatal("unexpected database dependency")
	}
	for _, file := range []string{"responses.json", "responses.rb"} {
		if projectFile(t, dest, "parts/responses/"+file) != projectFile(t, library, file) {
			t.Fatal(file)
		}
	}
	projectProcess(t, dest, "ruby", "-e", `require_relative "config/environment"
require_relative "parts"
client=Rack::MockRequest.new(Rails.application)
abort unless client.get("/private").status == 501
parts=JSON.parse(File.read("shifter-project.json")).fetch("parts")
item=parts.fetch("responses").fetch("report").fetch("responses").fetch(0)
handler=ShiftedResponses.fetch(item.fetch("key"))
response=Rack::MockRequest.new(handler).get("/private")
abort response.inspect unless response.status==403 && response.body=="blocked\n"`)
}
