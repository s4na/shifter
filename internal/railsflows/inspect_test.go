package railsflows

import (
	"testing"

	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/railsflows/program"
	"github.com/s4na/shifter/internal/railsresponses"
	"github.com/s4na/shifter/internal/routes"
)

func analyze(t *testing.T, source string, pending ...routes.Route) program.Report {
	t.Helper()
	files := map[string]string{"controller.rb": source}
	replies, err := railsresponses.InspectFiles(files, nil)
	if err != nil {
		t.Fatal(err)
	}
	filters, err := params.InspectRails(files)
	if err != nil {
		t.Fatal(err)
	}
	report, err := Inspect(files, pending, replies, filters)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestUsesStayInsideManualOperations(t *testing.T) {
	r := routes.Route{Method: "POST", Path: "/samples", Target: "samples#create"}
	report := analyze(t, `class SamplesController < ApplicationController
  def create
    permitted = sample_params
    @record = Item.find(params[:id])
    if @record.update(permitted)
      head :no_content
    elsif @record.conflict?
      head :conflict
    else
      render json: @record.errors
    end
  end
  private
  def sample_params
    params.require(:sample).permit(:name)
  end
end`, r)
	if len(report.Flows) != 1 || len(report.Issues) != 0 {
		t.Fatal(report)
	}
	f := report.Flows[0]
	if len(f.Hooks) != 7 || len(f.Steps) != 3 || f.Hooks[0].Kind != "around" ||
		f.Steps[0].Op != "run" || f.Steps[1].Op != "run" || f.Steps[2].Op != "if" {
		t.Fatal(f)
	}
	if len(f.Hooks[1].Inputs) != 1 || f.Hooks[1].Inputs[0].Filter != "sample_params" ||
		len(f.Hooks[2].Inputs) != 2 || f.Hooks[2].Inputs[0].Kind != "possible_read" || f.Hooks[2].Inputs[1].Kind != "params" {
		t.Fatal(f.Hooks)
	}
	if _, err := report.Generate(); err != nil {
		t.Fatal(err)
	}
	report.Flows[0].Hooks = f.Hooks[:len(f.Hooks)-1]
	if _, err := report.Generate(); err == nil {
		t.Fatal("generated a plan without the dynamic response hook")
	}
}

func TestRespondToLeavesMismatchedMediaTypesForManualHandling(t *testing.T) {
	r := routes.Route{Method: "GET", Path: "/samples", Target: "samples#index"}
	report := analyze(t, `class SamplesController < ActionController::Base
  def index
    respond_to do |format|
      format.html { render json: { ok: true } }
      format.text { redirect_to "/next" }
      format.json do
        if ready?
          render plain: "ok"
        else
          render json: { ok: false }
        end
      end
    end
  end
end`, r)
	if len(report.Flows) != 1 || len(report.Issues) != 0 {
		t.Fatal(report)
	}
	choices := report.Flows[0].Steps[0].Formats
	branch := choices["json"][0]
	if choices["html"][0].Op != "finish" || choices["text"][0].Op != "finish" ||
		branch.Then[0].Op != "finish" || branch.Else[0].Op != "reply" {
		t.Fatal(choices)
	}
}

func TestSkipsAmbiguousOrUnsupportedPlans(t *testing.T) {
	var pending []routes.Route
	for _, action := range []string{"looped", "rescued", "plain", "post", "hidden", "ambiguous", "ambiguous"} {
		pending = append(pending, routes.Route{Method: "GET", Path: "/" + action, Target: "samples#" + action, File: "config/routes.rb", Line: 7})
	}
	report := analyze(t, `class SamplesController < ApplicationController
  def looped
    items.each { |item| transform(item) }
    head :ok
  end
  def rescued
    head :ok
  rescue StandardError
    head :bad_request
  end
  def plain
    perform_work
  end
  def post
    render plain: "not terminal"
    audit!
    head :ok
  end
  def ambiguous; head :ok; end
  private
  def hidden; head :ok; end
end`, pending...)
	if len(report.Flows) != 0 || len(report.Issues) != len(pending) {
		t.Fatal(report)
	}
}

func TestActionsAndRepliesUseTheSameVisibility(t *testing.T) {
	var pending []routes.Route
	for _, name := range []string{"show", "copy", "helper"} {
		pending = append(pending, routes.Route{Method: "GET", Path: "/" + name, Target: "samples#" + name})
	}
	report := analyze(t, `class SamplesController < ApplicationController
  private
  public def show; head :no_content; end
  def copy; head :no_content; end
  public :copy
  def helper; head :no_content; end
end`, pending...)
	if len(report.Flows) != 2 || len(report.Issues) != 1 {
		t.Fatal(report)
	}
	for index, plan := range report.Flows {
		if plan.Bindings[0][2] != pending[index].Target || len(plan.Steps) != 1 || plan.Steps[0].Op != "reply" {
			t.Fatal(plan)
		}
	}
}
