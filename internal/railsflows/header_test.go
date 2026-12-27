package railsflows

import (
	"testing"

	"github.com/s4na/shifter/internal/routes"
)

func TestCustomHeaderAndBodyShareOneTerminalOperation(t *testing.T) {
	var pending []routes.Route
	for _, action := range []string{"label", "dynamic", "standard", "invalid", "call", "status", "read", "after", "double", "extra", "block", "skip", "fixed"} {
		pending = append(pending, routes.Route{Method: "GET", Path: "/" + action, Target: "badges#" + action})
	}
	pending = append(pending, routes.Route{Method: "GET", Path: "/shadowed", Target: "shadow#show"})
	report := analyze(t, `class BadgesController < ActionController::API
  def label
    value, version = source
    record
    response.set_header("X-Revision-2", version)
    render plain: value, status: :accepted
  end
  def dynamic; v = version; response.set_header(name, v); render json: rows; end
  def standard; v = version; response.set_header("Location", v); render json: rows; end
  def invalid; v = version; response.set_header("X-Bad\r\n", v); render json: rows; end
  def call; response.set_header("X-Day", value); render json: rows; end
  def status; v = version; self.status = 201; response.set_header("X-Day", v); render json: rows; end
  def read; v = version; response.set_header("X-Day", v); render plain: response.body; end
  def after; v = version; response.set_header("X-Day", v); save; render json: rows; end
  def double; v = version; response.set_header("X-A", v); response.set_header("X-B", v); render json: rows; end
  def extra; v = version; response.set_header("X-Day", v); render json: rows, location: path; end
  def block; v = version; response.set_header("X-Day", v) { log }; render json: rows; end
  def skip; v = version; response&.set_header("X-Day", v); render json: rows; end
  def fixed; v = version; response.set_header("X-Day", v); render plain: "fixed"; end
end
class ShadowController < ActionController::API
  def response; different; end
  def show; v = version; response.set_header("X-Day", v); render json: rows; end
end`, pending...)
	if len(report.Flows) != 1 || len(report.Issues) != len(pending)-1 {
		t.Fatal(report)
	}
	f := report.Flows[0]
	if len(f.Hooks) != 4 || f.Hooks[1].Kind != "run" || f.Hooks[2].Kind != "run" || f.Hooks[3].Kind != "finish" {
		t.Fatal(f)
	}
	body := f.Hooks[3].Body
	if body == nil || body.Kind != "plain" || body.Status != 202 || body.Header == nil ||
		body.Header.Name != "X-Revision-2" || body.Header.Source != "controller.rb:5:5" || body.Call != nil {
		t.Fatal(body)
	}
	if _, err := report.Generate(); err != nil {
		t.Fatal(err)
	}
}
