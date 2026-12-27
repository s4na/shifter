package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRailsRedirectRoundTrip(t *testing.T) {
	root := frameworkSource(t, `Rails.application.routes.draw do
  get "old", to: redirect("/fresh")
  scope constraints: {format: :html}, defaults: {format: "html"} do
    namespace :library do
      get "last" => redirect("/latest/book", status: 307)
    end
  end
  get "read/:slug", to: redirect { |p, r| "#{r.script_name}/pages/#{p[:slug]}" }
end`)
	t.Setenv("SHIFTER_ORIGIN", "http://127.0.0.1")
	convert := func(dir, direction string) string {
		t.Helper()
		p, err := Inspect(direction, dir)
		if err != nil || len(p.Endpoints) != 3 || len(p.Issues) != 0 {
			t.Fatal(err, p)
		}
		files, err := Generate(direction, p, false)
		if err != nil {
			t.Fatal(err)
		}
		return serverFixture(t, files)
	}
	middle := convert(root, "to-go")
	restored := convert(middle, "to-rails")
	inputs := [][3]string{
		{"GET", "/old?later=1", ""}, {"HEAD", "/old.json", ""},
		{"GET", "/library/last.html", ""}, {"GET", "/library/last", ""},
		{"GET", "/read/two-3", ""}, {"HEAD", "/read/four.json", ""},
		{"GET", "/read/%61?slug=other", ""},
	}
	before := frameworkResponses(t, root, inputs, false)
	goResult := frameworkResponses(t, middle, inputs, true)
	after := frameworkResponses(t, restored, inputs, false)
	for i, input := range inputs {
		if !strings.HasPrefix(before[i].Location, "http://127.0.0.1/") || before[i] != goResult[i] || after[i] != before[i] {
			t.Errorf("%v: original %+v, Go %+v, restored %+v", input, before[i], goResult[i], after[i])
		}
	}
	invalid := [][3]string{{"GET", "/read/a%2Fb", ""}, {"GET", "/read/%2e%2e", ""}, {"GET", "/read/%0D%0A", ""}}
	for _, target := range []struct {
		dir      string
		goTarget bool
	}{{middle, true}, {restored, false}} {
		check := func(requests [][3]string) {
			t.Helper()
			for i, response := range frameworkResponses(t, target.dir, requests, target.goTarget) {
				if response.Status != 501 || response.Location != "" || response.Body != "" {
					t.Errorf("%v: %+v", requests[i], response)
				}
			}
		}
		t.Setenv("SHIFTER_ORIGIN", "http://127.0.0.1")
		check(invalid)
		for _, value := range []string{"https://example.invalid/path", "http://example.invalid:80", "https://example.invalid:443"} {
			t.Setenv("SHIFTER_ORIGIN", value)
			check(inputs[:1])
		}
	}
}

func TestRedirectRequiresKnownFramework(t *testing.T) {
	root := frameworkSource(t, `Rails.application.routes.draw { get "old", to: redirect("/fresh") }`)
	file := filepath.Join(root, "Gemfile.lock")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.ReplaceAll(string(data), "8.1.4.1", "7.0.10")), 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		plan, err := Inspect("to-go", root)
		if err != nil || len(plan.Endpoints) != 0 || len(plan.Routes) != 1 || len(plan.Issues) != 1 || !strings.Contains(plan.Issues[0].Reason, "Gemfile.lock") {
			t.Fatal(plan, err)
		}
		if i == 0 {
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
		}
	}
}
