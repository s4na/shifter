package railsflows

import (
	"testing"

	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/railsflows/program"
	"github.com/s4na/shifter/internal/railsresponses"
	"github.com/s4na/shifter/internal/routes"
)

func TestViewChoicesRespectFormatAndKeepPriorWork(t *testing.T) {
	const source = `class PanelsController < ActionController::Base
  def show; end
  def copy; @item = load_record; end
  def edit; render "panels/show", status: :accepted; end
  def list
    respond_to do |format|
      format.html { render :show }
      format.json
    end
  end
  def unsafe; render params[:template]; end
  def bad; render :show, layout: false; end
  def absent; render :missing; end
  def invalid; render :show, status: 204; end
  def joined; render :show; audit!; end
  def traversal; render "../panels/show"; end
  def empty; end
  def forbidden; self.status = :forbidden; @item = 1; end
  def altered; self.content_type = "text/plain"; render :show; end
  def handled; @_response_body = ["handled"]; end
  def header; headers["Content-Type"] = "text/plain"; render :show; end
  def changed; response.status = 404; render :show; end
  def earlier; return render(:show) unless hidden?; head :not_found; end
end
class BoxesController < ActionController::API
  def show; end
end`
	var pending []routes.Route
	for _, name := range []string{"show", "copy", "edit", "list", "unsafe", "bad", "absent", "invalid", "joined", "traversal", "empty", "earlier", "forbidden", "altered", "handled", "header", "changed"} {
		pending = append(pending, routes.Route{Method: "GET", Path: "/" + name, Target: "panels#" + name})
	}
	pending = append(pending, routes.Route{Method: "GET", Path: "/box", Target: "boxes#show"})
	const show = "panels/show.json.jbuilder"
	views := []string{show, "panels/forbidden.json.jbuilder", "panels/handled.json.jbuilder", "boxes/show.json.jbuilder", "panels/copy.json.jbuilder", "panels/list.json.jbuilder"}
	report, err := InspectWithViews(map[string]string{"controller.rb": source}, pending, railsresponses.Report{}, params.Report{}, views)
	if err != nil || len(report.Flows) != 5 || len(report.Issues) != 13 {
		t.Fatal(report, err)
	}
	want := map[string]program.View{
		"/show":    {Name: show, Status: 200, Implicit: true},
		"/copy":    {Name: "panels/copy.json.jbuilder", Status: 200, Implicit: true},
		"/edit":    {Name: show, Status: 202},
		"/list":    {Name: "panels/list.json.jbuilder", Status: 200, Implicit: true},
		"/earlier": {Name: show, Status: 200},
	}
	for _, f := range report.Flows {
		path := f.Bindings[0][1]
		if path == "/copy" && (len(f.Steps) != 2 || f.Steps[0].Op != "run") {
			t.Fatal(f)
		}
		for _, h := range f.Hooks {
			if h.View == nil {
				continue
			}
			if h.Kind != "finish" || *h.View != want[path] {
				t.Fatal(h, path)
			}
			delete(want, path)
		}
	}
	if len(want) > 0 {
		t.Fatal(want)
	}
	files, err := report.Generate()
	if err != nil || files["views.go"] == nil {
		t.Fatal(err)
	}
}
