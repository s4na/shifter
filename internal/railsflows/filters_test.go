package railsflows

import (
	"testing"

	"github.com/s4na/shifter/internal/routes"
)

func TestFilterSitesUseTheExactExpression(t *testing.T) {
	r := routes.Route{Method: "POST", Path: "/notes", Target: "notes#create"}
	report := analyze(t, `class NotesController < ActionController::API
  def create
    save(params.permit(:one), params.expect(:two), self.checked)
  end
  private
  def checked; self.params.require(:memo).permit(:body); end
end`, r)
	if len(report.Flows) != 1 || len(report.Issues) != 0 {
		t.Fatal(report)
	}
	hooks := report.Flows[0].Hooks
	if len(hooks) != 2 || hooks[1].Kind != "finish" || len(hooks[1].Inputs) != 3 {
		t.Fatal(hooks)
	}
	for i, name := range []string{"create", "create_2", "checked"} {
		u := hooks[1].Inputs[i]
		if u.Filter != name || u.Kind != "filter" || u.Source != []string{
			"controller.rb:3:10", "controller.rb:3:31", "controller.rb:3:52",
		}[i] {
			t.Fatal(u)
		}
	}
	if _, err := report.Generate(); err != nil {
		t.Fatal(err)
	}
	hooks[1].Inputs[1].Source = hooks[1].Inputs[0].Source
	if _, err := report.Generate(); err == nil {
		t.Fatal("accepted two filters at one source location")
	}
}

func TestUnresolvedFilterAloneDoesNotCreateAFlow(t *testing.T) {
	r := routes.Route{Method: "PATCH", Path: "/notes", Target: "notes#update"}
	for _, source := range []string{
		"def update; save(params.permit(:body)); end; def params; custom; end",
		"def update; save(helper.checked); end; def checked; params.permit(:body); end",
		"def update; save(checked); end; def checked; audit; params.permit(:body); end",
		"def update; save(checked); end; def checked; params.permit(:body); end; prepend Overrides",
		"def update; save(params.permit(:body).merge(owner: current_user)); end",
		"def update; save((params.permit(:body)).merge(owner: current_user)); end",
		"def update; save(checked.permit(:other)); end; def checked; params.permit(:body); end",
		"def update; save(checked.merge(owner: current_user)); end; def checked; params.permit(:body); end",
		"def update; save(((self.checked)).merge(owner: current_user)); end; def checked; params.permit(:body); end",
	} {
		report := analyze(t, "module Overrides; def checked; super; end; end\n"+
			"class NotesController < ActionController::API\n"+source+"\nend", r)
		if len(report.Flows) != 0 || len(report.Issues) != 1 {
			t.Fatal(source, report)
		}
	}
}
