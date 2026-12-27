package railsflows

import (
	"bytes"
	"testing"

	"github.com/s4na/shifter/internal/routes"
)

func TestPathInputsRequireEveryBinding(t *testing.T) {
	r := routes.Route{Method: "GET", Path: "/notes/:id", Target: "notes#show"}
	alt := r
	alt.Path = "/archive/:id"
	report := analyze(t, `class NotesController < ActionController::API
  def show
    load(params[:id], params.fetch("id"), self.params.dig(:id), params[:page])
  end
end`, r, alt)
	if len(report.Flows) != 1 || len(report.Issues) != 0 || len(report.Flows[0].Bindings) != 2 {
		t.Fatal(report)
	}
	h := report.Flows[0].Hooks[1]
	if h.Kind != "finish" || len(h.Inputs) != 4 || h.Inputs[3].Kind != "params" {
		t.Fatal(h)
	}
	for i, site := range []string{"controller.rb:3:10", "controller.rb:3:23", "controller.rb:3:43"} {
		if u := h.Inputs[i]; u.Kind != "path" || u.Path != "id" || u.Source != site {
			t.Fatal(i, u)
		}
	}
	files, err := report.Generate()
	code := files["flows.go"]
	if err != nil || !bytes.Contains(code, []byte("PathValue")) || bytes.Contains(code, []byte("/parts/")) {
		t.Fatal(err, string(code))
	}
	report.Flows[0].Bindings[1][1] = "/archive/:code"
	if _, err := report.Generate(); err == nil {
		t.Fatal("accepted an unavailable path variable")
	}
}

func TestUncertainPathInputsDoNotBecomeReusable(t *testing.T) {
	source := `class NotesController < ActionController::Base
  def show; load(params[:id]); end
  def edit; load(params[key]); end
  def change; params[:id] = 1; load(params[:id]); end
  def update; params.merge!(id: 1); load(params[:id]); end
  def replace; self.params = fresh; load(params[:id]); end
  def aliasing; copy = params; load(params[:id]); end
  def read; load(params.fetch(:id, default)); end
  def nested; load(params.dig(:id, :other)); end
  def mutate; (params[:id]).replace("other"); load(params[:id]); end
  def copy; id = params[:id]; id.replace("other"); load(params[:id]); end
  def shared; id = (params[:id]); @key = id; @key << "x"; load(params[:id]); end
  def assigned; @id ||= params[:id]; @id.replace("x"); load(params[:id]); end
  def multiple; key, value = params[:id], "x"; key.replace(value); load(params[:id]); end
  def required; id = params.require(:id); id.replace("x"); load(params[:id]); end
  def changed; params.required(:id).replace("x"); load(params[:id]); end
  def checked; params.expect(:id).replace("x"); load(params[:id]); end
  def permitted; id = params.permit(:id)[:id]; id.replace("x"); load(params[:id]); end
end
class ExtendedController < NotesController
  def params; custom; end
  def show; load(params[:id]); end
end`
	var pending []routes.Route
	for _, action := range []string{
		"show", "edit", "change", "update", "replace", "aliasing", "read", "nested",
		"mutate", "copy", "shared", "assigned", "multiple", "required", "changed", "checked", "permitted",
	} {
		pending = append(pending, routes.Route{Method: "GET", Path: "/" + action + "/:id", Target: "notes#" + action})
	}
	pending = append(pending,
		routes.Route{Method: "GET", Path: "/archive/:code", Target: "Notes#show"},
		routes.Route{Method: "GET", Path: "/extended/:id", Target: "extended#show"},
	)
	report := analyze(t, source, pending...)
	if len(report.Flows) != 0 || len(report.Issues) != len(pending) {
		t.Fatal(report)
	}
}

func TestPassingAStoredPathValueStillExposesItsRead(t *testing.T) {
	r := routes.Route{Method: "GET", Path: "/notes/:id", Target: "notes#show"}
	report := analyze(t, `class NotesController < ActionController::API
  def show
    id = params[:id]
    load(id)
  end
end`, r)
	if len(report.Flows) != 1 || len(report.Issues) != 0 {
		t.Fatal(report)
	}
	inputs := report.Flows[0].Hooks[1].Inputs
	if len(inputs) != 1 || inputs[0].Kind != "path" || inputs[0].Path != "id" {
		t.Fatal(inputs)
	}
}
