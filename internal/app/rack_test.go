package app

import "testing"

func TestConstantRackRoundTrip(t *testing.T) {
	original := frameworkSource(t, `Rails.application.routes.draw do
  get "live", to: ->(env) { [200, { "content-type" => "application/json" }, ["{", '"ready":true', "}"]] }
  scope format: false, constraints: { token: %r{[^/]+} } do
    get "badges/:token", to: ->(_) { [202, { "content-type" => "text/plain; charset=utf-8" }, ['#{literal}']] }
    get "badges", to: ->(_) { [200, { "content-type" => "application/json" }, ['[1, 2]']] }
  end
end`)
	convert := func(root, direction string) string {
		t.Helper()
		plan, err := Inspect(direction, root)
		if err != nil || len(plan.Endpoints) != 3 || len(plan.Issues) > 0 {
			t.Fatal(plan, err)
		}
		files, err := Generate(direction, plan, false)
		if err != nil {
			t.Fatal(err)
		}
		return serverFixture(t, files)
	}
	middle := convert(original, "to-go")
	restored := convert(middle, "to-rails")
	inputs := [][3]string{{"GET", "/live", ""}, {"HEAD", "/live", ""}, {"GET", "/live.json", ""},
		{"GET", "/badges/a.b.c", ""}, {"GET", "/badges", ""}, {"HEAD", "/badges/a.b", ""}, {"GET", "/badges/h%2Ej", ""}}
	rails := frameworkResponses(t, original, inputs, false)
	goResults := frameworkResponses(t, middle, inputs, true)
	again := frameworkResponses(t, restored, inputs, false)
	if rails[0].Body != `{"ready":true}` || rails[3].Status != 202 || rails[3].Body != "#{literal}" {
		t.Fatal(rails)
	}
	for i, input := range inputs {
		if rails[i] != goResults[i] || rails[i] != again[i] {
			t.Errorf("%v Rails %v Go %v restored %v", input, rails[i], goResults[i], again[i])
		}
	}
}
