package compiler

import (
	"strings"
	"testing"
)

func TestControllerConcernsAcrossFiles(t *testing.T) {
	files := map[string]string{
		"app/controllers/ink.rb": `class InkController < ActionController::API
  ACTIVE = false
  include Paint::Dots
  skip_before_action :grid, only: :ink
end
class ChalkController < ActionController::API
  include Paint::Dots
end`,
		"app/controllers/concerns/dots.rb": `require "active_support/concern"
module Paint
  ACTIVE = true
  module Dots
    extend ActiveSupport::Concern
    included do
      before_action :point, if: -> { ACTIVE }
    end
    include Grid
    def ink
      render plain: draw
    end
    private
    def point
      @stroke = "dot"
    end
  end
  module Grid
    extend ActiveSupport::Concern
    included do
      before_action :grid
    end
    private
    def grid
      @stroke = "grid"
    end
    def draw
      @stroke
    end
  end
end`,
	}
	code, err := CompileRoutes(files, map[string]string{"ink#ink": "InkController", "chalk#ink": "ChalkController"})
	if err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{"InkController", "ChalkController"} {
		ordered(t, code,
			`v.before("`+owner+`", "grid", nil, nil, false,`,
			`v.before("`+owner+`", "point", nil, nil, false,`,
			`c.constant("::Paint::ACTIVE")`,
			`v.method("`+owner+`", "draw", false, false,`,
			`v.method("`+owner+`", "ink", false, true,`,
		)
	}
	if strings.Count(code, "v.before(") != 5 || !strings.Contains(code, `v.before("InkController", "grid", []string{"ink"}, nil, true,`) {
		t.Fatal("expected one skip and independent filters for each controller")
	}
}

func TestRejectUnsafeControllerConcerns(t *testing.T) {
	const marker = "extend ActiveSupport::Concern; "
	const action = "def ink; head :ok; end"
	for _, tc := range []struct{ name, body, host, extra string }{
		{"dynamic import", "", "include decide", ""},
		{"import block", "", "include Coat do; head :ok; end", ""},
		{"import receiver", "", "self.include Coat", ""},
		{"plain module", "", "include Coat, Veil", "module Veil; end"},
		{"wrong host", "", "", "class Veil; include Coat; end"},
		{"unbound", "def unused; unknown; end", "", ""},
		{"cycle", "include Veil", "include Coat", "module Veil; " + marker + "include Coat; end"},
		{"controller collision", action, "include Coat", ""},
		{"module collision", "def brush; end", "include Veil, Coat", "module Veil; " + marker + "def brush; end; end"},
		{"multiple blocks", "included {}; included {}", "include Coat", ""},
		{"block parameter", "included do |host|; end", "include Coat", ""},
		{"declaration effect", "record_load", "include Coat", ""},
		{"initializer", "SHADE = load_shade", "include Coat", ""},
		{"singleton hook", "def self.append_features(base); end", "include Coat", ""},
		{"dispatch hook", "def process_action; end", "include Coat", ""},
		{"missing callback", "included { before_action :absent }", "include Coat", ""},
		{"unsupported callback", "included { around_action :ink }", "include Coat", ""},
		{"included effect", "included { record_load }", "include Coat", ""},
		{"class method", "class_methods { def brush; end }", "include Coat", ""},
		{"visibility side effect", "included { private }", "include Coat", ""},
		{"unknown call", "def brush; mystery; end", "include Coat", ""},
		{"host constant capture", "def brush; SHADE; end", "SHADE = true; include Coat", ""},
		{"reference to flattened module", "", "include Coat; def brush; Coat; end", ""},
		{"external nested module", "", "include Coat", "module Coat::ClassMethods; end"},
		{"shadowed concern", "", "module Coat; end; include Coat", ""},
		{"shadowed namespace", "", "module Tools; end; include Tools::Wrap", "module Tools::Wrap; " + marker + "include Coat; end"},
		{"shadowed include", "", "def self.include(mod); end; include Coat", ""},
		{"shadowed ancestry", "", "def self.<(mod); true; end; include Coat", ""},
		{"replaced callback builder", "included { before_action :ink }", "def self._insert_callbacks(a, b); end; include Coat", ""},
		{"replaced normalization", "included { before_action :ink, only: :show }", "def self._normalize_callback_options(o); end; include Coat", ""},
		{"overridden action name", "included { before_action :gate, only: :ink }; def gate; head :forbidden; end", "def action_name; 'other'; end; include Coat", ""},
		{"shadowed block", "included { before_action :ink }", "def self.class_eval; end; include Coat", ""},
		{"shadowed callback", "included { before_action :ink }", "def self.before_action(key); end; include Coat", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{
				"paint.rb": "module Coat\n" + marker + tc.body + "\nend\n" + tc.extra,
				"ink.rb":   "class InkController < ActionController::API\n" + tc.host + "\n" + action + "\nend",
			}
			code, err := CompileRoutes(files, map[string]string{"ink#ink": "InkController"})
			if err == nil || code != "" || !strings.Contains(err.Error(), "line ") {
				t.Fatalf("want a source-free rejection, got %q, %v", code, err)
			}
		})
	}
}
