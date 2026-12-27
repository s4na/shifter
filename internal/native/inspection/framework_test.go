package inspection

import (
	"slices"
	"testing"
)

func TestGeneratedHTTPStillSkipsClasses(t *testing.T) {
	root := input(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  get "spindles", to: ->(_) { [200, { "content-type" => "application/json" }, ["[]"]] }
end`,
		"app/alpha.rb": `class SpindleMaker < SpindleJob
  def perform
    unsupported_side_effect
  end
end
module Actions
  class SpindleChannel < ActionCable::Channel::Base
    def subscribed; end
    def receive(input); end
  end
end`,
		"app/jobs/spindle.rb": `class Spindle; end`,
		"app/other.rb": `class SpindleJob < ActiveJob::Base; end
class SpindleMail < ActionMailer::Base
  def notify; end
end
class SpindleLive < ActionCable::Connection::Base; end`,
	})
	r, first := inspect(t, "to-go", root)
	want := []SkippedClass{
		{"job", 1, 1, 1, 1}, {"channel", 1, 7, 3, 2}, {"job", 3, 1, 1, 0},
		{"mailer", 3, 2, 1, 1}, {"connection", 3, 5, 1, 0},
	}
	if r.Result != "generated" || r.Framework == nil || !r.Framework.Complete ||
		!slices.Equal(r.Framework.Skipped, want) || r.NoSkippedClasses() {
		t.Fatalf("missed skipped classes: %s", first)
	}
	if _, again := inspect(t, "to-go", root); again != first {
		t.Fatal("unstable class inventory")
	}
}

func TestPartialFrameworkScope(t *testing.T) {
	root := input(t, map[string]string{
		"config/routes.rb": "Rails.application.routes.draw do; get 'spindles', to: 'spindles#index'; end",
		"app/other.rb":     "class SpindleJob < ActiveJob::Base; end",
		"app/syntax.rb":    "class SpindleMailer <",
	})
	r, _ := blocked(t, "to-go", root, "syntax")
	if r.Framework == nil || r.Framework.Complete || len(r.Framework.Skipped) != 1 ||
		r.Framework.Skipped[0].Kind != "job" || r.NoSkippedClasses() {
		t.Fatalf("incorrect partial inventory: %+v", r.Framework)
	}
}

func TestUnindexedFrameworkClass(t *testing.T) {
	root := input(t, map[string]string{
		"config/routes.rb": "Rails.application.routes.draw do; get 'spindles', to: 'spindles#index'; end",
		"app/other.rb": `class SpindleJob < ActiveJob::Base; end
module Box
  if true
    class SpindleMail < ActionMailer::Base; end
  end
end`,
	})
	r, _ := blocked(t, "to-go", root, "class")
	if r.Framework == nil || r.Framework.Complete || len(r.Framework.Skipped) != 1 ||
		r.Framework.Skipped[0].Kind != "job" {
		t.Fatalf("missed unindexed declaration: %+v", r.Framework)
	}
}

func TestScopeRequiresPositiveEvidence(t *testing.T) {
	for _, scope := range []*FrameworkScope{nil, {Complete: true}, {Skipped: []SkippedClass{}}} {
		if (Report{Framework: scope}).NoSkippedClasses() {
			t.Fatalf("accepted incomplete scope: %+v", scope)
		}
	}
}

func TestIndexAssignmentDependencies(t *testing.T) {
	root := input(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  get "one", to: "spindles#show"
  get "two", to: "spindles#other"
end`,
		"app/other.rb": `class SpindlesController < ActionController::API
  def show
    self[1] ||= 2
    head :ok
  end
  def other
    values = {}
    values[1] &&= 2
    head :ok
  end
  def [](key)
    missing_reader
  end
  def []=(key, value)
    missing_writer
  end
end`,
	})
	r, _ := blocked(t, "to-go", root, "method")
	var linked []int
	for _, p := range r.Problems {
		if p.Stage == "method" && slices.Equal(p.CandidateRoutes, []int{1}) {
			linked = append(linked, p.Line)
		}
	}
	if !slices.Equal(linked, []int{12, 15}) {
		t.Fatalf("missed indexed helper: %v", linked)
	}
}
