package native

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const htmlController = `class ApplicationController < ActionController::Base
end

class MarksController < ApplicationController
  def show
    name = params[:name]
    @name = name
    @quiet = params[:quiet]
    @labels = ["<red>", "blue & green"]
  end

  def plain
    render plain: "direct"
  end
end
`

const marksView = `<% if @name %>
<h1><%= @name %></h1>
<% else %>
<h1>Marks</h1>
<% end %>
<% unless @quiet %>
<ul><% @labels.each do |label| %><li><%= label %></li><% end %></ul>
<% end %>
`

const marksLayout = `<main><%= yield %></main>`

func htmlInput(t *testing.T, view, layout string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"app/controllers/marks_controller.rb":    htmlController,
		"app/views/marks/plain.html.erb":         "<p>unused</p>",
		"app/views/layouts/application.html.erb": layout,
		"config/routes.rb": `Rails.application.routes.draw do
  get "/marks", to: "marks#show"
  get "/marks/plain", to: "marks#plain"
end`,
	}
	if view != "" {
		files["app/views/marks/show.html.erb"] = view
	}
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Both servers must produce the same escaped bytes, including layout and
// control-line whitespace. An explicit plain response must skip the view.
func TestNativeHTMLResponses(t *testing.T) {
	dir := htmlInput(t, marksView, marksLayout)
	files, err := ToGo(dir)
	if err != nil {
		t.Fatal(err)
	}
	const html = "text/html; charset=utf-8"
	files["html_cases.json"], err = json.Marshal([]struct{ Method, Path, Action, Media, Body string }{
		{"GET", "/marks?name=%3C%26%22%27%3E", "show", html, `<main><h1>&lt;&amp;&quot;&#39;&gt;</h1>
<ul><li>&lt;red&gt;</li><li>blue &amp; green</li></ul>
</main>`},
		{"GET", "/marks?quiet=yes", "show", html, "<main><h1>Marks</h1>\n</main>"},
		{"HEAD", "/marks", "show", html, ""},
		{"GET", "/marks/plain", "plain", "text/plain; charset=utf-8", "direct"},
	})
	if err != nil {
		t.Fatal(err)
	}
	files["html_test.go"] = []byte(`package main
import (
  "encoding/json"
  "net/http/httptest"
  "os"
  "testing"
)
func TestHTML(t *testing.T) {
  handler, err := NewHandler(nil, "sqlite3")
  if err != nil { t.Fatal(err) }
  data, err := os.ReadFile("html_cases.json")
  if err != nil { t.Fatal(err) }
  var cases []struct{ Method, Path, Media, Body string }
  if err := json.Unmarshal(data, &cases); err != nil { t.Fatal(err) }
  for _, tc := range cases {
    request := httptest.NewRequest(tc.Method, tc.Path, nil)
    request.Header.Set("Accept", "text/html")
    out := httptest.NewRecorder()
    handler.ServeHTTP(out, request)
    media := out.Header().Get("Content-Type")
    if out.Code != 200 || media != tc.Media || out.Body.String() != tc.Body {
      t.Errorf("%s %s: unexpected HTML response: %d %q %q", tc.Method, tc.Path, out.Code, media, out.Body.String())
    }
  }
}`)
	check := exec.CommandContext(t.Context(), "ruby", "-raction_controller", "-rrack/mock", "-rrack/head", "-rjson", "-e", htmlController+`
MarksController.prepend_view_path(ARGV.fetch(0))
JSON.parse(File.read("html_cases.json")).each do |test|
  endpoint = Rack::Head.new(MarksController.action(test.fetch("Action")))
  out = Rack::MockRequest.new(endpoint).request(test.fetch("Method"), test.fetch("Path"), "HTTP_ACCEPT" => "text/html")
  unless out.status == 200 && out.content_type == test.fetch("Media") && out.body == test.fetch("Body")
    abort "unexpected Rails response for #{test}: #{out.status} #{out.content_type} #{out.body.inspect}"
  end
end`, filepath.Join(dir, "app/views"))
	runFixture(t, files, check)
}

func TestNativeHTMLRejectsIncompleteTemplates(t *testing.T) {
	for _, tc := range []struct{ name, view, layout string }{
		{"missing", "", marksLayout},
		{"dynamic", "<%= raw @name %>", marksLayout},
		{"missing yield", marksView, "<main>unused</main>"},
		{"dynamic yield", marksView, "<main><%= yield :heading %></main>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files, err := ToGo(htmlInput(t, tc.view, tc.layout))
			if err == nil || files != nil {
				t.Fatalf("expected rejection without generated files, got %d files, %v", len(files), err)
			}
		})
	}
}
