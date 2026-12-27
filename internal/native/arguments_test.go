package native

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Observe the arguments and side effects through both HTTP implementations.
func TestNativeMethodArguments(t *testing.T) {
	const source = `class Dial
  def initialize(trace:, offset: 5)
    @trace = trace
    @offset = offset
  end
  def sample(value = mark(2), scale:, base: mark(value + @offset), flag: true)
    [value, scale, base, flag]
  end
  def self.pair(options = {}, scale: 3)
    [options[:scale], scale]
  end
  private
  def mark(value)
    @trace << value
    value
  end
end

class MarksController < ActionController::API
  before_action :start_trace
  def show(scale: 4)
    dial = Dial.new(trace: @trace)
    readings = [
      dial.sample(scale: mark(scale)),
      dial.sample(nil, flag: mark(false), base: nil, scale: mark(6)),
      Dial.pair({scale: 7}), Dial.pair(scale: 8), unpack_options(scale: 9),
      missing(dial), unknown(dial), @trace
    ]
    render json: readings
  end
  private
  def start_trace(trace: [])
    @trace = trace
  end
  def mark(value)
    @trace << value
    value
  end
  def unpack_options(options)
    options[:scale]
  end
  def missing(dial)
    dial.sample({scale: 1})
  rescue ArgumentError
    "missing"
  end
  def unknown(dial)
    dial.sample(scale: 1, extra: 2)
  rescue ArgumentError
    "unknown"
  end
end
`
	checkArgumentResponse(t, source, `[[2,4,7,true],[null,6,null,false],[7,3],[null,8],9,"missing","unknown",[4,2,7,false,6]]`)
}

func checkArgumentResponse(t *testing.T, source, expected string) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"app/controllers/marks_controller.rb": source,
		"config/routes.rb": `Rails.application.routes.draw do
  get "/marks", to: "marks#show"
end`,
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	files, err := ToGo(dir)
	if err != nil {
		t.Fatal(err)
	}
	files["expected.json"] = []byte(expected)
	files["arguments_test.go"] = []byte(`package main
import (
  "net/http/httptest"
  "os"
  "testing"
)
func TestArguments(t *testing.T) {
  handler, err := NewHandler(nil, "sqlite3")
  if err != nil { t.Fatal(err) }
  expected, err := os.ReadFile("expected.json")
  if err != nil { t.Fatal(err) }
  out := httptest.NewRecorder()
  handler.ServeHTTP(out, httptest.NewRequest("GET", "/marks", nil))
  if out.Code != 200 || out.Body.String() != string(expected) {
    t.Fatalf("unexpected response: %d %q", out.Code, out.Body.String())
  }
}`)
	runFixture(t, files, exec.CommandContext(t.Context(), "ruby", "-raction_controller", "-rrack/mock", "-e", source+`
out = Rack::MockRequest.new(MarksController.action(:show)).get("/marks")
abort "unexpected response: #{out.status} #{out.body.inspect}" unless out.status == 200 && out.body == File.read("expected.json")
`))
}
