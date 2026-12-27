package native

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func partialInput(t *testing.T, view string) string {
	t.Helper()
	dir := htmlInput(t, view, marksLayout)
	for name, text := range map[string]string{
		"_label": "<b>光 & 'red'</b>\r\n",
		"_empty": "",
		"label":  "not a partial",
	} {
		if err := os.WriteFile(filepath.Join(dir, "app/views/marks", name+".html.erb"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// A render keeps output-tag whitespace even if its result is empty.
// The final line must stay literal when the empty partial joins "<" to "%=".
func TestNativeLiteralPartials(t *testing.T) {
	dir := partialInput(t, `  <% if @name %>
  <%= render "marks/label" %>
  <% end %>
<%= render 'marks/empty' %>  <% if @name %>
<%= @name %><% end %>
<% @labels.each do |label| %><%= render "marks/label" %><%= label %><% end %>
<<%= render "marks/empty" %>%= @name %>`)
	// A plain class cannot be included as a Rails view helper.
	const support = `class CardHelper
  def render(path); "unrelated"; end
end
module MarksHelper
  def label_text; "other"; end
end
`
	if err := os.WriteFile(filepath.Join(dir, "app/support.rb"), []byte(support), 0600); err != nil {
		t.Fatal(err)
	}
	files, err := ToGo(dir)
	if err != nil {
		t.Fatal(err)
	}
	const want = "<main>  <b>光 & 'red'</b>\n\n  \n&lt;tag&gt;\n" +
		"<b>光 & 'red'</b>\n&lt;red&gt;<b>光 & 'red'</b>\nblue &amp; green\n<%= @name %></main>"
	files["partial_test.go"] = fmt.Appendf(nil, `package main
import (
  "net/http/httptest"
  "testing"
)
func TestPartial(t *testing.T) {
  handler, err := NewHandler(nil, "sqlite3")
  if err != nil { t.Fatal(err) }
  req := httptest.NewRequest("GET", "/marks?name=%%3Ctag%%3E", nil)
  req.Header.Set("Accept", "text/html")
  out := httptest.NewRecorder()
  handler.ServeHTTP(out, req)
  if out.Code != 200 || out.Body.String() != %q {
    t.Fatalf("unexpected partial response: %%d %%q", out.Code, out.Body.String())
  }
}`, want)
	check := exec.CommandContext(t.Context(), "ruby", "-raction_controller", "-rrack/mock", "-e", support+htmlController+`
MarksController.prepend_view_path(ARGV.fetch(0))
out = Rack::MockRequest.new(MarksController.action("show")).get("/marks?name=%3Ctag%3E", "HTTP_ACCEPT" => "text/html", input: "")
abort "unexpected Rails partial response: #{out.status} #{out.body.inspect}" unless out.status == 200 && out.body == ARGV.fetch(1)
`, filepath.Join(dir, "app/views"), want)
	runFixture(t, files, check)
}

func TestNativeRejectsPartialOverrides(t *testing.T) {
	for _, source := range []string{
		`module ApplicationHelper; def render(path); "hidden"; end; end`,
		`module MarksHelper; def view_renderer; nil; end; end`,
		`class ActionView::Base; def render(path); "hidden"; end; end`,
	} {
		dir := partialInput(t, `<%= render "marks/label" %>`)
		if err := os.WriteFile(filepath.Join(dir, "app/override.rb"), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		files, err := ToGo(dir)
		if files != nil || err == nil || !strings.Contains(err.Error(), "supported HTML template") {
			t.Fatalf("expected rejection of view override, got %d files, %v", len(files), err)
		}
	}
}

func TestRejectOverwrittenViewState(t *testing.T) {
	dir := partialInput(t, `<%= render "marks/label" %>`)
	path := filepath.Join(dir, "app/controllers/marks_controller.rb")
	for _, change := range []string{
		"def show\n    @view_renderer = nil",
		"before_action :configure_view\n  def configure_view; @lookup_context = nil; end\n  def show",
	} {
		code := strings.Replace(htmlController, "def show", change, 1)
		if err := os.WriteFile(path, []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
		files, err := ToGo(dir)
		if err == nil || files != nil || !strings.Contains(err.Error(), "unsupported browser controller state") {
			t.Fatalf("accepted shadowed view state: %v", err)
		}
	}
}
