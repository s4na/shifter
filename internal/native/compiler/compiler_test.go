package compiler

import (
	"strings"
	"testing"
)

func TestCompileRoutesAndOrderedDeclarations(t *testing.T) {
	source := map[string]string{
		"subclass.rb": `module Lab
  class LampsController < SecuredController
    FLAG = false
    skip_before_action :screen, unless: -> { request.has_header?("HTTP_X_TOKEN") }
    before_action :describe, only: [:read]
    def read
      render json: { colour: @colour, shade: SHADE }
    end
    private
    def describe
      @colour = "green"
    end
  end

  class SecuredController < ActionController::API
    FLAG = true
    SHADE = "light"
    before_action :screen, if: -> { FLAG }
    rescue_from IndexError, JSON::JSONError, ActionDispatch::Http::Parameters::ParseError, ActiveModel::ForbiddenAttributesError do
      head :bad_request
    end
    rescue_from KeyError do
      head :not_found
    end
    private
    def screen
      head :unauthorized unless request.get_header("HTTP_X_TOKEN") == "yellow"
    end
  end
end`,
		"models.rb": `class Lens < ActiveRecord::Base
  self.table_name = "optics"
  has_many :rays, -> { order(:phase) }
end
class Ray < ActiveRecord::Base
  belongs_to :lens
  def self.adjust
    transaction { raise ActiveRecord::Rollback }
  end
end`,
	}
	got, err := CompileRoutes(source, map[string]string{"lab/lamps#read": "Lab::LampsController"})
	if err != nil {
		t.Fatal(err)
	}
	ordered(t, got,
		`c.constant("::Lab::SecuredController::SHADE")`,
		`v.define("Lab::SecuredController", "ActionController::API")`,
		`v.define("Lab::LampsController", "Lab::SecuredController")`,
		`v.before("Lab::SecuredController", "screen", nil, nil, false, func(`,
		`c.constant("::Lab::SecuredController::FLAG")`,
		`v.rescue("Lab::SecuredController", []string{"KeyError"}`,
		`v.before("Lab::LampsController", "screen", nil, nil, true, func(`,
		`return !truth(`,
		`v.before("Lab::LampsController", "describe", []string{"read"}, nil, false, nil, false)`,
		`v.method("Lab::LampsController", "read", false, true,`,
		`v.method("Lab::LampsController", "describe", false, false,`,
	)
	ordered(t, got,
		`v.model("Lens", "optics", "id")`,
		`v.association("Lens", "rays", "has_many", "Ray", "lens_id", "phase")`,
		`v.model("Ray", "rays", "id")`,
		`v.association("Ray", "lens", "belongs_to", "Lens", "lens_id", "")`,
	)
}

func TestCompileControlFlow(t *testing.T) {
	got, err := Compile(map[string]string{"math.rb": `class PrismBox
  class Mismatch < StandardError; end
  def compute(n, base = 2)
    return nil if n.nil? || n <= 0
    raw = [[n, base], [1, 2]]
    raw.map do |left, right|
      left * right
    end
  rescue KeyError, Mismatch
    []
  end
  def sample(data)
    a, b = data
    a && b&.fetch("stamp", @last = a)
  end
end`})
	if err != nil {
		t.Fatal(err)
	}
	ordered(t, got,
		"if len(args) > 1 {", "= int64(2)", "return c.protect(",
		`"nil?"`, "if !truth(", `"<="`, "if truth(", "return any(nil)",
		`"map"`, "func(args ...any) any", "args = c.unpack(args)", `"*"`, `[]string{"KeyError", "PrismBox::Mismatch"}`,
		"unpack([]any{", "if truth(", "== nil {", "return any(nil)", "} else {",
		`"stamp"`, `c.set("@last",`, `"fetch"`,
	)
}

func TestCompileRejectsIncompleteApplications(t *testing.T) {
	const parent = `class Secure < ActionController::API
  before_action :check
  private
  def check
    head :forbidden
  end
end
`
	const action = "def show; head :ok; end"
	for _, tc := range []struct{ name, base, body string }{
		{"not a controller", "StandardError", action},
		{"wrong parent", "Unresolved", action},
		{"private action", "Secure", "private; " + action},
		{"required parameter", "Secure", "def show(required); head :ok; end"},
		{"no method", "Secure", "def self.show; head :ok; end"},
		{"missing filter", "Secure", "before_action :missing; " + action},
		{"bad override", "Secure", "def check(value); end; " + action},
		{"controller constructor", "Secure", "def initialize; raise ArgumentError; end; " + action},
		{"controller factory", "Secure", "def self.new; raise ArgumentError; end; " + action},
		{"custom dispatch", "Secure", "def process_action(name); raise ArgumentError; end; " + action},
		{"custom persistence", "Secure", "class Pigment < ActiveRecord::Base; def save!; raise ArgumentError; end; end; " + action},
		{"unknown guard", "Secure", "skip_before_action :check, if: :unknown; " + action},
		{"mixed skip", "Secure", "skip_before_action :check, unless: -> { false }, only: :show; " + action},
		{"class call", "Secure", "around_action :check; " + action},
		{"write in initializer", "Secure", "SIDE = self.new.show; " + action},
		{"reflection", "Secure", "def show; send(:check); end"},
		{"unknown call", "Secure", "def show; missing; head :ok; end"},
		{"unknown receiver method", "Secure", "def show; request.unknown; head :ok; end"},
		{"unhandled block", "Secure", "def show; request.get_header('HTTP_X') { check }; end"},
		{"unknown constant", "Secure", "def show; Missing.call; end"},
		{"unknown block selector", "Secure", "def show; [].map(&:unavailable); end"},
		{"unsupported parameters", "Secure", "def show; params.permit!; end"},
		{"dynamic permit", "Secure", "def show; params.permit(params[:key]); end"},
		{"nested permit", "Secure", "def show; params.require(:item).permit(data: {}); end"},
		{"mass assignment", "Secure", "def show; @tile.update!(params); end"},
		{"cache options", "Secure", "CACHE = Redis.new(url: 'redis://example.test', ssl: true); " + action},
		{"environment block", "Secure", "def show; ENV.fetch('HUE') { check }; end"},
		{"array pattern", "Secure", "def show; [].any?(String); end"},
		{"session TLS", "Secure", "def show; Net::HTTP.start('example.test', 443, use_ssl: true) {}; end"},
		{"session splat TLS", "Secure", "def show; Net::HTTP.start('example.test', 443, **{use_ssl: true}) {}; end"},
		{"session proxy", "Secure", "def show; Net::HTTP.start('example.test', 80, nil, 8000) {}; end"},
		{"nonlocal return", "Secure", "def show; [].map { return head :ok }; end"},
		{"unsupported render", "Secure", "def show; render template: 'ok'; end"},
		{"invalid bytes", "Secure", `def show; render plain: "\xFF"; end`},
		{"out of range", "Secure", "def show; render json: 9223372036854775808; end"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := parent + "class PanelController < " + tc.base + "\n" + tc.body + "\nend"
			got, err := CompileRoutes(map[string]string{"private-source.rb": source},
				map[string]string{"panel#show": "PanelController"})
			if err == nil || got != "" || strings.Contains(err.Error(), "private-source") || !strings.Contains(err.Error(), "line ") {
				t.Fatalf("want a source-free diagnostic and no partial code, got %q, %v", got, err)
			}
		})
	}
}

func TestCompilerServiceOptions(t *testing.T) {
	got, err := Compile(map[string]string{"signal.rb": `class Signal
  BUFFER = Redis.new(url: ENV.fetch("SIGNAL_URL"), timeout: 1)
  def sample
    Net::HTTP.start("example.test", 80, open_timeout: 4) { |c| c.post("/", "ok") }
  end
end`})
	if err != nil {
		t.Fatal(err)
	}
	ordered(t, got, `c.constant("::Net::HTTP")`, `sym("open_timeout")`, `"start"`, `"post"`,
		`v.constant("Signal", "BUFFER"`, `c.constant("::Redis")`, `c.constant("::ENV")`)
}

func TestCompilerRefusesImplicitRecordInheritance(t *testing.T) {
	got, err := Compile(map[string]string{"layers.rb": `class Zone < ActiveRecord::Base; end
class Region < Zone; end`})
	if err == nil || got != "" {
		t.Fatal("concrete subclasses require a shared table and type filtering")
	}
}

func ordered(t *testing.T, got string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		_, remainder, ok := strings.Cut(got, part)
		if !ok {
			t.Fatalf("missing or misplaced %q in %s", part, got)
		}
		got = remainder
	}
}
