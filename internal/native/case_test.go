package native

import (
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/native/compiler"
)

func TestNativeCase(t *testing.T) {
	const source = `class MarksController < ActionController::API
  def show
    @trace = []
    codes = ["S", :red, "a\nb", "tall", 2, nil, false, true, [], {}].map { |code| label(code) }
    hit = case
    when mark(nil), mark(false)
      "wrong"
    when mark(0), mark(1)
      "zero"
    when mark(2)
      "later"
    end
    miss = case hit
    when "other"
      1
    end
    render json: [codes, hit, miss, @trace]
  end
  def label(code)
    case mark(code)
    when "s", "S"
      1
    when :red
      2
    when /A.B/im
      3
    when String
      4
    when 1, 2
      5
    when nil, false
      6
    when Array, Hash
      7
    else
      8
    end
  end
  def mark(value)
    @trace << value
    value
  end
end`
	checkArgumentResponse(t, source, `[[1,2,3,4,5,6,6,8,7,7],"zero",null,["S","red","a\nb","tall",2,null,false,true,[],{},null,false,0]]`)
}

func TestRejectCasePatterns(t *testing.T) {
	for _, pattern := range []string{"1..3", "probe", "*[1]", "/a/x", "Custom"} {
		source := "class Custom; end; class MarksController < ActionController::API; def show; case 1; when " + pattern + "; head :ok; end; end; end"
		code, err := compiler.CompileRoutes(map[string]string{"marks.rb": source}, map[string]string{"marks#show": "MarksController"})
		if err == nil || code != "" || !strings.Contains(err.Error(), "unsupported") {
			t.Fatalf("expected case rejection for %q", pattern)
		}
	}
}
