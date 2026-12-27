package native

import (
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/native/compiler"
)

func TestNativeBaseController(t *testing.T) {
	const source = `class ApplicationController < ActionController::Base
  before_action :select_shade
  private
  def select_shade
    @shade = request.get_header("HTTP_X_SHADE") || "green"
  end
end
class MarksController < ApplicationController
  def show
    if @shade == "quiet"
      head :no_content
    elsif @shade == "green"
      render json: {shade: @shade}
    else
      render plain: @shade
    end
  end
end
`
	checkArgumentResponse(t, source, `{"shade":"green"}`)
}

func TestBaseControllerRegistrations(t *testing.T) {
	source := map[string]string{"marks.rb": `class MarksController < ActionController::Base
  def show
    return head(:ok)
  end
end`}
	actions := map[string]string{"marks#show": "MarksController"}
	for _, tc := range []struct {
		name    string
		methods map[string][]string
		allowed bool
	}{
		{"read", map[string][]string{"marks#show": {"GET", "HEAD"}}, true},
		{"unknown", nil, false},
		{"empty", map[string][]string{"marks#show": {}}, false},
		{"shared write", map[string][]string{"marks#show": {"GET", "POST"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, err := compiler.CompileHTTP(source, actions, "", tc.methods)
			if tc.allowed {
				if err != nil || code == "" {
					t.Fatalf("expected a compiled browser action, got %v", err)
				}
			} else if err == nil || code != "" || !strings.Contains(err.Error(), "GET or HEAD") {
				t.Fatalf("expected rejection without partial code, got %q, %v", code, err)
			}
		})
	}
}

func TestBaseControllerRefusesUntranslatedBehavior(t *testing.T) {
	const action = "def show; head :ok; end"
	for _, tc := range []struct{ name, body, reason string }{
		{"empty", "def show; end", "explicit browser controller response"},
		{"one branch", "def show; head :ok if params[:ready]; end", "explicit browser controller response"},
		{"early return", "def show; return if params[:skip]; head :ok; end", "explicit browser controller response"},
		{"default return", "def show(x = (return if params[:skip])); head :ok; end", "browser action default"},
		{"double render", "def show; head :ok; render plain: 'done'; end", "explicit browser controller response"},
		{"response state", "def show; @_response_body = ['done']; head :ok; end", "controller state"},
		{"rescue", "rescue_from KeyError do; nil; end; " + action, "explicit rescue response"},
		{"custom render", "def render(options); nil; end; def show; render plain: 'done'; end", "controller override"},
		{"custom verification", "def verify_authenticity_token; head :forbidden; end; " + action, "controller override"},
		{"class hook", "def self.inherited(child); end; " + action, "controller override"},
		{"accessor", "thread_mattr_accessor :head; " + action, "controller accessor"},
		{"shadowed superclass", "module ActionController; end; class Inner < ActionController::Base; end; " + action, "shadowed constant path"},
		{"forgery policy", "protect_from_forgery with: :exception; " + action, "unsupported class call"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "class MarksController < ActionController::Base\n" + tc.body + "\nend"
			code, err := compiler.CompileHTTP(map[string]string{"marks.rb": source},
				map[string]string{"marks#show": "MarksController"}, "", map[string][]string{"marks#show": {"GET"}})
			if err == nil || code != "" || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("expected %q without partial code, got %q, %v", tc.reason, code, err)
			}
		})
	}
}
