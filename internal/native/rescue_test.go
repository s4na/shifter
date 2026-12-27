package native

import (
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/native/compiler"
)

func TestNativeMethodRescue(t *testing.T) {
	const source = `class MarksController < ActionController::API
  def show
    @trace = []
    render json: [pick(nil), pick(KeyError), pick(ArgumentError), pick(RuntimeError),
                  outer(ArgumentError), outer(RuntimeError), outer(KeyError), @trace]
  end

  private
  def pick(kind)
    label = "first"
    raise kind if kind
    "normal"
  rescue IndexError, ArgumentError
    label
  rescue KeyError
    "shadowed"
  rescue
    "default"
  end

  def outer(kind)
    relay(kind)
  rescue KeyError
    "key"
  rescue RuntimeError
    "runtime"
  end

  def relay(kind)
    raise kind
  rescue ArgumentError
    raise KeyError
  rescue KeyError
    @trace << "reraised"
    pick(ArgumentError)
    raise
  end
end`
	checkArgumentResponse(t, source, `["normal","first","first","default","key","runtime","key",["reraised"]]`)
}

func TestRejectUnsupportedMethodRescue(t *testing.T) {
	const prefix = `class Notice < ActiveJob::Base; end
class Matcher
  def self.===(error); true; end
end
class MarksController < ActionController::API
  VALUE = 1
  def show
    head :ok
  rescue KeyError
    head :not_found
`
	compile := func(tail string) (string, error) {
		files := map[string]string{"marks.rb": prefix + tail + "\nend\nend"}
		return compiler.CompileRoutes(files, map[string]string{"marks#show": "MarksController"})
	}
	if code, err := compile("rescue; head :bad_request"); err != nil || !strings.Contains(code, `[]string{"StandardError"}`) {
		t.Fatalf("expected bare rescue to select StandardError, got %q, %v", code, err)
	}
	for _, tail := range []string{
		"rescue => error; head :bad_request",
		"rescue *[ArgumentError]; head :bad_request",
		"rescue Unknown; head :bad_request",
		"rescue Notice; head :bad_request",
		"rescue VALUE; head :bad_request",
		"rescue ENV; head :bad_request",
		"rescue Matcher; head :bad_request",
		"rescue; retry",
		"rescue; begin; head :ok; rescue; head :bad_request; end",
		"else; head :ok",
		"ensure; head :ok",
	} {
		code, err := compile(tail)
		if err == nil || code != "" || !strings.Contains(err.Error(), "line ") {
			t.Errorf("expected rejection for %q, got %q, %v", tail, code, err)
		}
	}
}

func TestRejectCustomExceptionConstruction(t *testing.T) {
	for _, declaration := range []string{
		"def initialize(code:); @code = code; end",
		"def self.exception; ArgumentError.new; end",
		"def exception; ArgumentError.new; end",
	} {
		source := "class Fault < StandardError; " + declaration + `; end
class MarksController < ActionController::API
  def show
    raise Fault
  rescue Fault
    head :ok
  rescue ArgumentError
    head :bad_request
  end
end`
		code, err := compiler.CompileRoutes(map[string]string{"marks.rb": source}, map[string]string{"marks#show": "MarksController"})
		if code != "" || err == nil || !strings.Contains(err.Error(), "unsupported exception construction") {
			t.Fatalf("expected rejection of exception construction, got %v", err)
		}
	}
}
