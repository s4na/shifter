package callbacks

import (
	"fmt"
	"os/exec"
	"testing"

	"github.com/s4na/shifter/internal/routes"
)

func TestInheritedHeaderAndRescue(t *testing.T) {
	files := map[string]string{"controller.rb": string(read(t, "testdata/failures.rb"))}
	report, err := Inspect(files, []routes.Route{{Target: "meters#show"}})
	if err != nil || len(report.Issues) != 0 || len(report.Chains) != 1 {
		t.Fatal(err, report)
	}
	generated, err := Generate(report)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := exec.Command("ruby", "-raction_controller", "-rrack/mock", "-rjson", "-r./testdata/failures", "-e", `
       client = Rack::MockRequest.new(MetersController.action(:show))
       begin
         $events = []
         client.get("/", "HTTP_X_BADGE" => "late")
         abort "expected Rails to refuse a second response"
       rescue AbstractController::DoubleRenderError
       end
       puts JSON.generate([nil, "", "valid", "invalid", "delay"].map do |value|
         $events = []
         res = client.get("/", value ? {"HTTP_X_BADGE"=>value} : {})
         {status: res.status, body: res.body, media: res["Content-Type"].to_s, events: $events}
       end)
    `).Output()
	if err != nil {
		t.Fatal(err)
	}
	testGenerated(t, generated, expected, "testdata/failures_test.go.txt")
}

func TestUnresolvedExceptionsAndHeaderTests(t *testing.T) {
	files := map[string]string{}
	var registrations []routes.Route
	for i, line := range []string{
		`skip_before_action :access, if: -> { request.has_header?("HTTP_X_CHECK") || override }`,
		`skip_before_action :access, unless: -> { request.has_header?("HTTP_AUTHORIZATION") }`,
		`skip_before_action :access, if: -> { request.has_header?("HTTP_X_A") }, only: :show`,
		`rescue_from Fault do; side_effect; render json: {error: "problem"}, status: 502; end`,
		`rescue_from Fault do; render json: {error: exception}, status: 502; end`,
		`rescue_from Fault do; render json: {error: "\xFF"}, status: 503; end`,
		`skip_before_action :access, if: -> { request.has_header?("HTTP_X_\xFF") }`,
		`rescue_from from_config do; render json: {error: "broken"}, status: 503; end`,
	} {
		target := fmt.Sprintf("Meter%d", i)
		files[target+".rb"] = "class " + target + "Controller < ActionController::API\n before_action :access\n " + line + "\nend"
		registrations = append(registrations, routes.Route{Target: fmt.Sprintf("meter%d#show", i)})
	}
	report, err := Inspect(files, registrations)
	if err != nil || len(report.Chains) != len(registrations) {
		t.Fatal(report, err)
	}
	for _, chain := range report.Chains {
		if len(chain.Issues) == 0 {
			t.Fatal(chain)
		}
	}
}
