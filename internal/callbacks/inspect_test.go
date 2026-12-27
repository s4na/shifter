package callbacks

import (
	"reflect"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/routes"
)

func TestEffectiveDeclarations(t *testing.T) {
	files := map[string]string{
		"base.rb": `class ApplicationController < ActionController::Base
  before_action :login, :load
  after_action :finish
end`,
		"shared.rb": `module Shared
  extend ActiveSupport::Concern
  included do
    before_action :check, if: :eligible?, unless: :disabled?
  end
end`,
		"items.rb": `class ItemsController < ApplicationController
  include Shared
  prepend_before_action :first, :second
  skip_before_action :login, only: [:index]
  before_action :load, except: :show
  around_action :measure
  def index; end
  def show; end
end`,
	}
	r, err := Inspect(files, []routes.Route{{Target: "items#index"}, {Target: "items#show"}, {Target: "items#index"}})
	if err != nil || len(r.Chains) != 2 {
		t.Fatal(r, err)
	}
	for i, c := range r.Chains {
		if len(c.Issues) != 0 {
			t.Fatal(c)
		}
		var got []string
		for _, s := range c.Steps {
			got = append(got, s.Kind+" "+s.Method)
			if s.Method == "check" && (s.File != "shared.rb" || s.Line != 4 || !reflect.DeepEqual(s.Guards, []Guard{{Condition: "if", Method: "eligible?"}, {Condition: "unless", Method: "disabled?"}})) {
				t.Fatal(s)
			}
		}
		want := [][]string{
			{"before second", "before first", "after finish", "before check", "before load", "around measure"},
			{"before second", "before first", "before login", "after finish", "before check", "around measure"},
		}
		if !reflect.DeepEqual(got, want[i]) {
			t.Fatal(got)
		}
	}
}

func TestUnresolvedChainsBlockExecution(t *testing.T) {
	cases := map[string]string{
		"guard":       "before_action :load, if: -> { check }",
		"external":    "include Unknown",
		"combined":    "skip_before_action :login, only: :show, except: :show",
		"inclusion":   "include Access",
		"outside":     "before_action :save",
		"parent":      "skip_before_action :absent",
		"block":       "before_action { dangerous }",
		"dynamic":     "register_login",
		"method":      "before_action action",
		"unknown":     "before_action :first, only: some_list",
		"string":      `before_action "login"`,
		"cycle":       "include Cycle",
		"reopen":      "before_action :load",
		"ambiguous":   "include Shared",
		"invalid":     "self.before_action :load, if: :test?, extra: true",
		"conditional": "skip_before_action :login, if: :test?",
	}
	files := map[string]string{
		"extra.rb": `class ReopenController; end
OutsideController.before_action :check
module Access
  extend ActiveSupport::Concern
  def self.append_features(base)
    super
    base.before_action :check
  end
end
module Cycle
  extend ActiveSupport::Concern
  include Cycle
end
module Shared; end
module AmbiguousController::Shared; end`,
	}
	var pending []routes.Route
	for name, macro := range cases {
		files[name+".rb"] = "class " + strings.ToUpper(name[:1]) + name[1:] + "Controller < ActionController::Base\n before_action :login\n " + macro + "\n def show; end\nend"
		pending = append(pending, routes.Route{Target: name + "#show"})
	}
	r, err := Inspect(files, pending)
	if err != nil || len(r.Chains) != len(cases) {
		t.Fatal(err, r)
	}
	for _, c := range r.Chains {
		if len(c.Issues) == 0 {
			t.Fatal("accepted unresolved behavior", c)
		}
	}
}

func TestConditionalSkipsKeepTheRegistrationForLaterSkips(t *testing.T) {
	files := map[string]string{"items.rb": `class ItemsController < ActionController::API
  before_action :guard, :note
  skip_before_action :guard, only: :show
  skip_before_action :guard, only: :index
end
class OtherController < ItemsController
  skip_before_action :guard
  skip_before_action :guard, only: :show
end`}
	r, err := Inspect(files, []routes.Route{{Target: "items#show"}, {Target: "items#index"}, {Target: "items#edit"}, {Target: "other#show"}})
	if err != nil || len(r.Chains) != 4 {
		t.Fatal(r, err)
	}
	for i, c := range r.Chains {
		if i == 3 {
			if len(c.Issues) == 0 {
				t.Fatal("second skip after removal", c)
			}
			continue
		}
		if len(c.Issues) != 0 || len(c.Steps) != []int{1, 1, 2}[i] || c.Steps[len(c.Steps)-1].Method != "note" {
			t.Fatal(c)
		}
	}
}
