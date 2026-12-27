package native

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/native/compiler"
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

func TestNativeNumberedBlockParameters(t *testing.T) {
	const source = `class MarksController < ActionController::API
  def show
    pairs = [[1, 2], [3], nil]
    offset = 5
    render json: [pairs.map { _1 }, pairs.map { [_2, _1] }, [1, 2].map { _1 + offset }]
  end
end
`
	checkArgumentResponse(t, source, `[[[1,2],[3],null],[[2,1],[null,3],[null,null]],[6,7]]`)
}

func TestNativeImplicitIt(t *testing.T) {
	const source = `class MarksController < ActionController::API
  def show
    rows = [[1, 2], [3]].map { it.map { it + 1 } }
    it = 5
    render json: [rows, [1, 2].map { it }]
  end
end
`
	version, err := exec.CommandContext(t.Context(), "ruby", "-e", "print RUBY_VERSION").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(string(version), "3.3.") {
		if got, err := compiler.Compile(map[string]string{"marks.rb": source}); err == nil || got != "" {
			t.Fatal("Ruby 3.3 treats implicit it as a method call")
		}
		return
	}
	checkArgumentResponse(t, source, `[[[2,3],[4]],[5,5]]`)
}

func TestBlockImplicitConversion(t *testing.T) {
	const source = `class Pair
  def initialize(value)
    @value = value
  end
  private
  def to_ary
    @value
  end
end
class MarksController < ActionController::API
  def show
    pair = Pair.new([2,3])
    a,b = pair
    render json: [[pair, Pair.new(nil)].map { _2 }, a, b, invalid]
  end
  def invalid
    [Pair.new(false)].map { _2 }
  rescue TypeError
    "invalid"
  end
end`
	checkArgumentResponse(t, source, `[[3,null],2,3,"invalid"]`)
}

func TestNativeMultipleTargets(t *testing.T) {
	const source = `class MarksController < ActionController::API
  def show
    @left, @right = 1, 2
    pair = (@right, @left = @left, @right)
    a, (@second, @third) = [4, [5]]
    @first, *@rest = pair
    @rest << 7
    last, other, *tail = [8]
    render json: [@left, @right, pair, a, @second, @third, @first, @rest, last, other, tail]
  end
end`
	checkArgumentResponse(t, source, `[2,1,[1,2],4,5,null,1,[2,7],8,null,[]]`)
}
