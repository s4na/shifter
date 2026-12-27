package discovery

import "testing"

func TestRackRequiresLiteralStatusHeaderAndChunks(t *testing.T) {
	plan, err := Rails(railsFixture(t, `Rails.application.routes.draw do
 get "dynamic", to: ->(env) { [200, {"content-type"=>"application/json"}, [env["payload"]]] }
 get "extra", to: ->(env) { track; [200, {"content-type"=>"application/json"}, ["1"]] }
 get "header", to: ->(env) { [200, {"content-type"=>"application/json", "vary"=>"accept"}, ["2"]] }
 get "secret", to: ->(env) { [200, {"content-type"=>"text/plain; charset=utf-8"}, ["#{value}"]] }
 get "wrong", to: ->(env) { [204, {"content-type"=>"application/json"}, ["3"]] }
 get "conditional", to: ->(env = evaluate) { [200, {"content-type"=>"application/json"}, ["4"]] }
 get "safe", to: ->(_) { [200, {"content-type"=>"application/json"}, ["5"]] }
end`))
	if err != nil || len(plan.Issues) != 6 || len(plan.Routes) != 1 || len(plan.Rack) != 1 || plan.Rack[plan.Routes[0].Target].Body != "5" {
		t.Fatal(err, plan)
	}
}

func TestWholeSegmentRejectsMixedConstraints(t *testing.T) {
	plan, err := Rails(railsFixture(t, `Rails.application.routes.draw do
  scope format: false, constraints: { key: %r{[^/]+} } do
    get "samples/:key", to: "samples#show"
    get "nested/:key/:other", to: "samples#show"
  end
  scope constraints: { key: %r{[^/]+} } do
    get "suffix/:key", to: "samples#show"
  end
  scope format: false, constraints: { key: %r{.+} } do
    get "any/:key", to: "samples#show"
  end
  scope format: false, constraints: { key: %r{[^/]+}i } do
    get "flag/:key", to: "samples#show"
  end
end`))
	if err != nil || len(plan.Issues) != 4 || len(plan.Routes) != 1 || plan.Routes[0].PathStyle != "go" {
		t.Fatal(plan, err)
	}
}
