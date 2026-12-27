package railsflows

import (
	"testing"

	"github.com/s4na/shifter/internal/routes"
)

func TestDirectRenderCallsKeepBindingsLocal(t *testing.T) {
	var pending []routes.Route
	for _, action := range []string{"copy", "label", "empty", "card"} {
		pending = append(pending, routes.Route{Method: "GET", Path: "/" + action + "/:id", Target: "badges#" + action})
	}
	report := analyze(t, `class BadgesController < ActionController::API
  def copy
    audit(params[:id])
    return self.card()
  end
  def label; tag(true); end
  def empty; tag(false); end
  def card; render plain: params[:id]; end
  private
  def tag(printed)
    logger.printed
    render json: { printed: }
  end
end`, pending...)
	if len(report.Flows) != 4 || len(report.Issues) != 0 {
		t.Fatal(report)
	}
	for i, f := range report.Flows {
		last := f.Hooks[len(f.Hooks)-1]
		if last.Body == nil || f.Hooks[0].Kind != "around" || last.Kind != "finish" {
			t.Fatal(f)
		}
		call := last.Body.Call
		if i == 3 {
			if call != nil || len(last.Inputs) != 1 || last.Inputs[0].Kind != "path" {
				t.Fatal(f)
			}
			continue
		}
		if len(f.Hooks) != 3 || f.Hooks[1].Kind != "run" || call == nil {
			t.Fatal(f)
		}
		if i == 0 {
			if call.Source != "controller.rb:4:12" || call.Target != "controller.rb:8:3" || call.Argument != nil ||
				len(last.Inputs) != 1 || last.Inputs[0].Kind != "params" || len(f.Hooks[1].Inputs) != 1 ||
				f.Hooks[1].Inputs[0].Kind != "path" {
				t.Fatal(f, call)
			}
		} else if call.Argument == nil || *call.Argument != (i == 1) {
			t.Fatal(f, call)
		}
	}
	if _, err := report.Generate(); err != nil {
		t.Fatal(err)
	}
}

func TestRenderCallsSkipAmbiguousDispatchAndDynamicArguments(t *testing.T) {
	var pending []routes.Route
	for _, action := range []string{"self_call", "other", "dynamic", "optional", "extra", "change", "headers_set", "parent", "loop_a", "loop_b", "nested", "altered", "nonterminal", "pass"} {
		pending = append(pending, routes.Route{Method: "GET", Path: "/" + action, Target: "badges#" + action})
	}
	pending = append(pending, routes.Route{Method: "GET", Path: "/mixed", Target: "mixed#show"})
	report := analyze(t, `class ParentController < ActionController::API
  def ambiguous; render json: old; end
end
class BadgesController < ParentController
  def self_call; self_call; end
  def other; peer.print_it(true); end
  def dynamic; print_it(open?); end
  def optional; defaulted(false); end
  def extra; print_it(true, false); end
  def change; mutated(true); end
  def headers_set; self.status = 201; print_it(false); end
  def parent; ambiguous; end
  def loop_a; loop_b; end
  def loop_b; loop_a; end
  def nested; one_more; end
  def altered; change_status; end
  def nonterminal; print_it(true); finish; end
  def pass; print_it(true) { other }; end
  private
  def print_it(flag); render json: { flag: }; end
  def defaulted(flag = true); render json: { flag: }; end
  def mutated(flag); flag = !flag; render json: { flag: }; end
  def ambiguous; render json: new_value; end
  def one_more; print_it(true); end
  def change_status; self.status = 201; render json: new_value; end
end
class MixedController < ActionController::API
  prepend External
  def show; emit; end
  def emit; render json: values; end
end`, pending...)
	if len(report.Flows) != 0 || len(report.Issues) != len(pending) {
		t.Fatal(report)
	}
}

func TestUnsupportedHelperKeepsTheManualCall(t *testing.T) {
	route := routes.Route{Method: "GET", Path: "/preview", Target: "badges#preview"}
	report := analyze(t, `class BadgesController < ActionController::API
  def preview
    return head(:forbidden) unless allowed?
    collect
  end
  def collect
    check
    rows.each { |r| append(r) }
    render json: result
  end
end`, route)
	if len(report.Flows) != 1 || len(report.Issues) != 0 {
		t.Fatal(report)
	}
	last := report.Flows[0].Hooks
	if len(last) != 4 || last[3].Key != "controller.rb:4:5" || last[3].Kind != "finish" || last[3].Body != nil {
		t.Fatal(last)
	}
}
