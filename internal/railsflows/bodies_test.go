package railsflows

import (
	"testing"

	"github.com/s4na/shifter/internal/routes"
)

func TestDynamicBodiesNeedTheFinalRenderAndKnownOptions(t *testing.T) {
	var pending []routes.Route
	for _, name := range []string{"show", "early", "data", "blocked", "choose", "altered", "fixed", "foreign", "blind", "later", "nested", "plain"} {
		pending = append(pending, routes.Route{Method: "GET", Path: "/" + name, Target: "notes#" + name})
	}
	report := analyze(t, `class NotesController < ActionController::API
  def show
    render json: { notes: [@note] }, status: :accepted
  end
  def early; return self.render(plain: label); end
  def data; result = lookup; render json: result; end
  def blocked; render json: payload, status: 204; end
  def choose; render json: payload, status: code; end
  def altered; self.content_type = "text/plain"; render json: payload; end
  def fixed; render json: { ok: true }; end
  def foreign; other.render json: payload; end
  def blind; render json: payload, callback: fn; end
  def later; render json: payload; log; end
  def nested; render json: head(:ok); end
  def plain; render plain: value, content_type: "text/html"; end
end`, pending...)
	if len(report.Flows) != 4 || len(report.Issues) != 8 {
		t.Fatal(report)
	}
	for _, f := range report.Flows {
		last := f.Steps[len(f.Steps)-1]
		if f.Bindings[0][1] == "/fixed" {
			if last.Op != "reply" {
				t.Fatal(f)
			}
			continue
		}
		h := f.Hooks[len(f.Hooks)-1]
		if last.Op != "finish" || h.Body == nil || h.Body.Source == "" || h.Key != last.Key {
			t.Fatal(f)
		}
		switch f.Bindings[0][1] {
		case "/show":
			if h.Body.Kind != "json" || h.Body.Status != 202 || h.Body.Source != "controller.rb:3:18" {
				t.Fatal(h.Body)
			}
		case "/early":
			if h.Body.Kind != "plain" || h.Body.Status != 200 {
				t.Fatal(h.Body)
			}
		case "/data":
			if h.Body.Kind != "json" || h.Body.Status != 200 {
				t.Fatal(h.Body)
			}
		default:
			t.Fatal(f)
		}
	}
	files, err := report.Generate()
	if err != nil || files["bodies.go"] == nil || files["views.go"] != nil {
		t.Fatal(err)
	}
}

func TestBodyRespectsNegotiatedFormat(t *testing.T) {
	r := routes.Route{Method: "GET", Path: "/notes", Target: "notes#index"}
	report := analyze(t, `class NotesController < ActionController::Base
  def index
    respond_to do |format|
      format.json { render json: rows }
      format.text { render plain: message }
      format.html { render json: rows }
    end
  rescue Missing
    render plain: reason
  end
end`, r)
	if len(report.Flows) != 1 || len(report.Flows[0].Hooks) != 6 {
		t.Fatal(report)
	}
	h := report.Flows[0].Hooks
	if h[2].Body == nil || h[3].Body == nil || h[4].Body != nil || h[5].Body != nil {
		t.Fatal(h)
	}
}
