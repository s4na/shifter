package railsflows

import (
	"reflect"
	"testing"

	"github.com/s4na/shifter/internal/routes"
)

func TestRescueClausesPreserveSourceOrder(t *testing.T) {
	r := routes.Route{Method: "GET", Path: "/notes", Target: "notes#index"}
	report := analyze(t, `class NotesController < ActionController::API
  def index
    load_data
    head :no_content
  rescue Catalog::Empty, ::Missing => problem
    log(problem)
    render json: {error: "missing"}, status: 404
  rescue Unavailable
    retry_later
  end
end`, r)
	if len(report.Flows) != 1 || len(report.Issues) != 0 {
		t.Fatal(report)
	}
	f := report.Flows[0]
	if len(f.Hooks) != 4 || len(f.Steps) != 2 || len(f.Rescues) != 2 {
		t.Fatal(f)
	}
	first, last := f.Rescues[0], f.Rescues[1]
	if first.Source != "controller.rb:5:3" || first.Variable != "problem" ||
		!reflect.DeepEqual(first.Classes, []string{"Catalog::Empty", "::Missing"}) ||
		len(first.Steps) != 2 || first.Steps[0].Op != "run" || first.Steps[1].Op != "reply" ||
		last.Source != "controller.rb:8:3" || last.Variable != "" ||
		!reflect.DeepEqual(last.Classes, []string{"Unavailable"}) ||
		len(last.Steps) != 1 || last.Steps[0].Op != "finish" {
		t.Fatal(f)
	}
	if _, err := report.Generate(); err != nil {
		t.Fatal(err)
	}
	f.Rescues[1].Source = first.Source
	if _, err := report.Generate(); err == nil {
		t.Fatal("accepted duplicate rescue key")
	}
	f.Rescues[1] = last
	f.Rescues[1].Steps[0].Key = "unknown"
	if _, err := report.Generate(); err == nil {
		t.Fatal("accepted missing rescue operation")
	}
}

func TestUnresolvedRescueDoesNotLeaveASuccessfulPath(t *testing.T) {
	r := routes.Route{Method: "GET", Path: "/notes", Target: "notes#index"}
	for _, body := range []string{
		"load_data; rescue; head :bad_request",
		"load_data; rescue error_class; head :bad_request",
		"load_data; rescue Missing => @problem; head :bad_request",
		"load_data; rescue Missing; retry",
		"load_data; rescue Missing; report; else; success",
		"load_data; rescue Missing; report; ensure; release",
		"begin; load_data; rescue Missing; report; end",
		"load_data; rescue Missing; report; rescue Other",
	} {
		report := analyze(t, "class NotesController < ActionController::API; def index; "+body+"; end; end", r)
		if len(report.Flows) != 0 || len(report.Issues) != 1 {
			t.Fatal(body, report)
		}
	}
}

func TestEarlierNegotiationRequiresManualRescueResponse(t *testing.T) {
	r := routes.Route{Method: "GET", Path: "/notes", Target: "notes#index"}
	report := analyze(t, `class NotesController < ActionController::Base
  def index
    respond_to { |f| f.json { lookup } }
  rescue Missing
    render plain: "missing", status: 404
  end
end`, r)
	if len(report.Flows) != 1 || len(report.Flows[0].Rescues) != 1 {
		t.Fatal(report)
	}
	if steps := report.Flows[0].Rescues[0].Steps; len(steps) != 1 || steps[0].Op != "finish" {
		t.Fatal(steps)
	}
}

func TestDirectResponseChangesInvalidateFixedReplies(t *testing.T) {
	r := routes.Route{Method: "GET", Path: "/notes", Target: "notes#index"}
	report := analyze(t, `class NotesController < ActionController::API
  def index
    self.content_type = "application/json"
    lookup
    render plain: "found"
  rescue Missing
    render plain: "missing", status: 404
  end
end`, r)
	if len(report.Flows) != 1 || len(report.Flows[0].Rescues) != 1 {
		t.Fatal(report)
	}
	f := report.Flows[0]
	if len(f.Steps) != 3 || f.Steps[2].Op != "finish" ||
		len(f.Rescues[0].Steps) != 1 || f.Rescues[0].Steps[0].Op != "finish" {
		t.Fatal(f)
	}
}
