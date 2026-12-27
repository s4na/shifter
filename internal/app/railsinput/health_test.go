package railsinput

import (
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/railsinput/catalog"
	"github.com/s4na/shifter/internal/routes"
)

const healthLock = `GEM
  remote: https://rubygems.org/
  specs:
    actionpack (8.1.4.1)
    railties (8.1.4.1)
`

func TestHealthRequiresMatchingFrameworkVersions(t *testing.T) {
	gitLock := strings.NewReplacer("GEM\n  remote: https://rubygems.org/", `GIT
  remote: https://github.com/rails/rails.git
  revision: 439aad5ac9b0af1c24ef0aa0ff05b0d07c9da9a7`, "8.1.4.1", "8.2.0.alpha").Replace(healthLock)
	for _, tc := range []struct {
		lock string
		ok   bool
	}{
		{healthLock, true},
		{gitLock, true},
		{strings.Replace(gitLock, "439aad5", "1234567", 1), false},
		{strings.ReplaceAll(healthLock, "8.1.4.1", "8.2.0.alpha"), false},
		{strings.ReplaceAll(healthLock, "8.1.4.1", "8.1.4"), false},
		{"", false},
		{strings.Replace(healthLock, "8.1.4.1", "8.1.4", 1), false},
		{strings.ReplaceAll(healthLock, "8.1.4.1", "7.2.0"), false},
		{strings.Replace(healthLock, "https://rubygems.org/", "https://example.invalid/", 1), false},
		{healthLock + healthLock, false},
	} {
		if got := lockedFramework([]byte(tc.lock)); got != tc.ok {
			t.Errorf("got %v for %q", got, tc.lock)
		}
	}
}

func TestHealthReadsConfigurationWithoutRunningInitializers(t *testing.T) {
	r := routes.Route{Method: "GET", Path: "/ready", Target: endpoint.HealthTarget, PathStyle: "rails"}
	input := catalog.Input{Routes: routes.Report{Routes: []routes.Route{r}}}
	for _, tc := range []struct {
		name, file, source string
		ok                 bool
	}{
		{"plain", "config/application.rb", "# config.time_zone = 'Alaska'\nraise 'do not run'", true},
		{"lookup", "app/models/entry.rb", "class Entry; def type; Mime::Type.lookup('text/html'); end; end", true},
		{"bytes", "lib/bytes.rb", `BINARY = "\xFF".b`, true},
		{"replacement", "app/controllers/rails/health_controller.rb", "class Rails::HealthController; end", false},
		{"initializer", "config/initializers/change.rb", "Rails::HealthController.class_eval { def show; end }", false},
		{"nested", "lib/check.rb", "module Rails; class HealthController; end; end", false},
		{"override", "config/application.rb", "Rails.const_set(:HealthController, Class.new)", false},
		{"base", "config/initializers/guard.rb", "ActionController::Base.before_action :authenticate", false},
		{"callback", "lib/check.rb", "ActiveSupport.on_load(:action_controller) { before_action :check }", false},
		{"timezone", "config/application.rb", "config.time_zone = 'Pacific Time (US & Canada)'", false},
		{"format", "config/environments/test.rb", "config.action_dispatch.ignore_accept_header = true", false},
		{"default format", "config/application.rb", "config.action_dispatch.ignore_accept_header ||= true", false},
		{"replace zone", "config/initializers/time.rb", "Time.zone &&= 'Tokyo'", false},
		{"change zone", "config/application.rb", "config.time_zone += ' (US & Canada)'", false},
		{"parallel", "lib/setup.rb", "foo, config.time_zone = 1, 'Tokyo'", false},
		{"registration", "config/application.rb", "Mime::Type.register 'text/plain', :json", false},
		{"missing version", "Gemfile.lock", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{"Gemfile.lock": healthLock}
			files[tc.file] = tc.source
			report, err := readActions(railsActionFiles(t, files), input)
			if err != nil {
				t.Fatal(err)
			}
			if tc.ok {
				if len(report.Issues) != 0 || len(report.Endpoints) != 1 || report.Endpoints[0].Kind != endpoint.RailsHealth {
					t.Fatal(report)
				}
			} else if len(report.Endpoints) != 0 || len(report.Issues) != 1 {
				t.Fatal("unsupported route must retain its diagnostic", report)
			}
		})
	}
}

func TestHealthChecksTheDeclarationAndKeepsOtherRoutes(t *testing.T) {
	r := routes.Route{Method: "GET", Path: "/ready", Target: endpoint.HealthTarget, PathStyle: "rails"}
	post, capture, other := r, r, r
	post.Method = "POST"
	capture.Path = "/:id/ready"
	other.Target = "checks#show"
	report, err := readActions(railsActionFiles(t, map[string]string{
		"Gemfile.lock":  healthLock,
		"controller.rb": "class ChecksController < ActionController::API; def show; head :ok; end; end",
	}), catalog.Input{Routes: routes.Report{Routes: []routes.Route{post, other, capture, r}}})
	if err != nil || len(report.Issues) != 2 || len(report.Endpoints) != 2 ||
		report.Endpoints[0].Kind != "empty" || report.Endpoints[1].Kind != endpoint.RailsHealth {
		t.Fatal(err, report)
	}
}

func TestHealthChecksControllerHookImports(t *testing.T) {
	r := routes.Route{Method: "GET", Path: "/ready", Target: endpoint.HealthTarget, PathStyle: "rails"}
	for _, imported := range []string{"", "class Helper; end", "Rails::HealthController.prepend Helper"} {
		files := map[string]string{
			"Gemfile.lock": healthLock,
			"lib/hook.rb":  `ActiveSupport.on_load(:action_controller) { require_relative "helper" }`,
		}
		if imported != "" {
			files["lib/helper.rb"] = imported
		}
		report, err := readActions(railsActionFiles(t, files), catalog.Input{Routes: routes.Report{Routes: []routes.Route{r}}})
		if err != nil || (len(report.Endpoints) == 1) != (imported == "class Helper; end") {
			t.Fatal(err, report)
		}
	}
}
