package inspection

import (
	"slices"
	"testing"
)

func TestAuditRelatedRoutes(t *testing.T) {
	root := input(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  get "first", to: "tones#index"
  get "static", to: ->(_) { [200, { "content-type" => "application/json" }, ["[]"]] }
  post "second", to: "tones#index"
  get "clean", to: "cards#index"
  get "direct", to: "tones#mix"
  get "foreign", to: "tones#external"
end`,
		"app/tones.rb": `class TonesController < ActionController::API
  def index
    combine
    self.combine
    head :ok
  end
  def combine
    index if false
    self.mix
  end
  def mix
    spindle_missing
  end
  def external
    params[:other].mix
    head :ok
  end
end
class CardsController < TonesController
  def mix
    head :ok
  end
end`,
	})
	r, _ := blocked(t, "to-go", root, "method")
	if !slices.Equal(r.Blocked, []int{5}) || len(r.Pending) > 0 {
		t.Fatalf("candidate changed route status: %+v", r)
	}
	for _, p := range r.Problems {
		if p.Stage == "method" && p.Line == 12 {
			if !slices.Equal(p.Routes, []int{5}) || !slices.Equal(p.CandidateRoutes, []int{1, 3}) {
				t.Fatalf("incorrect route candidates: %+v", p)
			}
			return
		}
	}
	t.Fatal("missing direct failure")
}

func TestAuditOwnActionWithIncompleteModules(t *testing.T) {
	root := input(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  get "ink", to: "inks#index"
  get "ink/show", to: "inks#show"
  get "ink/unknown", to: "inks#other"
  get "ink/hide", to: "inks#hide"
  post "ink", to: "inks#index"
  get "ink/early", to: "inks#early"
end`,
		"app/inks.rb": `module Pending
  extend ActiveSupport::Concern
  def early(required)
    head :ok
  end
end
class InksController < ActionController::API
  include Pending
  include Unknown
  def index
    spindle_missing
  end
  def show(id:)
    head :ok
  end
  private
  def hide
    head :ok
  end
end`,
	})
	r, _ := blocked(t, "to-go", root, "method", "action", "concern")
	if !slices.Equal(r.Blocked, []int{2, 4}) || !slices.Equal(r.Pending, []int{1, 3, 5, 6}) || r.MethodsChecked != 3 {
		t.Fatalf("incorrect direct action audit: %+v", r)
	}
	for _, p := range r.Problems {
		if p.Stage == "method" && p.Line == 11 {
			if len(p.Routes) > 0 || !slices.Equal(p.CandidateRoutes, []int{1, 5}) {
				t.Fatalf("unresolved include lost its candidates: %+v", p)
			}
			return
		}
	}
	t.Fatal("missing pending method")
}

func TestUnresolvedModuleCannotMakeAController(t *testing.T) {
	root := input(t, map[string]string{
		"config/routes.rb": "Rails.application.routes.draw do\n get 'hue', to: 'hues#index'\nend",
		"app/hues.rb":      "class HuesController; include Unknown; def index; end; end",
	})
	r, _ := blocked(t, "to-go", root, "action")
	if !slices.Equal(r.Blocked, []int{1}) || len(r.Pending) != 0 {
		t.Fatalf("missed invalid controller: %+v", r)
	}
}

func TestAuditUnexpandedBrowserReply(t *testing.T) {
	root := input(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  get "paper", to: "papers#index"
  get "paper/show", to: "papers#show"
  post "paper/show", to: "papers#show"
end`,
		"app/papers.rb": `class PapersController < ActionController::Base
  include Pending
  def index
    @tone = "blue"
  end
  def show
    head :ok
  end
end`,
	})
	r, _ := blocked(t, "to-go", root, "action")
	if !slices.Equal(r.Blocked, []int{1, 3}) || !slices.Equal(r.Pending, []int{2}) {
		t.Fatalf("missing browser checks: %+v", r)
	}
	for _, p := range r.Problems {
		if p.Stage == "class" && slices.Equal(p.CandidateRoutes, []int{1, 2, 3}) {
			return
		}
	}
	t.Fatal("missing controller candidates")
}
