package native

import (
	"testing"

	"github.com/s4na/shifter/internal/native/compiler"
)

func TestNativeArrayEnumeration(t *testing.T) {
	const source = `class SamplePair
  def initialize(trace)
    @trace = trace
  end
  def to_ary
    @trace << "pair"
    ["p", 7]
  end
  def select(value)
    value + 1
  end
end

class MarksController < ActionController::API
  def show
    pairs = [["a", 0], ["b", false], ["c", nil], ["d", ""], ["a", 4]]
    rows = [[2], [3, 4]]
    seen = []
    same = rows.each_with_index { |row, i| seen << [row, i] }
    same << [5]
    trace = []
    every = [0, "", false, 5].all? { |value| trace << value; value }
    none = [nil, false, 0, 6].none? { |value| trace << value; value }
    pair = SamplePair.new(trace)
    render json: [
      pairs.select { |key, value| value }, pairs.reject { _2 },
      pairs.filter_map { _2 }, [nil, false, [1, [2]], "x", [], pair].flat_map { _1 },
      seen, rows, every, none, [].all?, [].none?, [false, nil].none?, [0, ""].all?,
      pairs.to_h { |key, value| [key, value == 4] }, [pair].to_h, trace,
      malformed(7), malformed([1]), malformed([1, 2, 3]),
      [false, nil, 0].reject(&:nil?), pair.select(8)
    ]
  end
  private
  def malformed(value)
    [value].to_h { _1 }
  rescue TypeError
    "type"
  rescue ArgumentError
    "length"
  end
end
`
	const expected = `[[["a",0],["d",""],["a",4]],[["b",false],["c",null]],` +
		`[0,"",4],[null,false,1,[2],"x","p",7],` +
		`[[[2],0],[[3,4],1]],[[2],[3,4],[5]],false,false,true,true,true,true,` +
		`{"a":true,"b":false,"c":false,"d":false},{"p":7},[0,"",false,null,false,0,"pair","pair"],` +
		`"type","length","length",[false,0],9]`
	checkArgumentResponse(t, source, expected)
}

func TestRejectUnsupportedArrayEnumeration(t *testing.T) {
	for _, expr := range []string{
		"[].select", "[].reject", "[].filter_map", "[].flat_map", "[].each_with_index",
		"[].all?(Integer)", "[].none?(Integer) { true }", "[].to_h(1) { _1 }",
		"[].select(1) { true }", "[].each_with_index(&:to_s)", "[].map(&:reject)",
		"[].filter_map { missing }",
	} {
		t.Run(expr, func(t *testing.T) {
			source := "class MarksController < ActionController::API\ndef show; " + expr + "; head :ok; end\nend"
			got, err := compiler.Compile(map[string]string{"marks.rb": source})
			if err == nil || got != "" {
				t.Fatalf("expected rejection without partial code, got %q, %v", got, err)
			}
		})
	}
}

func TestArrayOperationCanNameAColumn(t *testing.T) {
	for _, expr := range []string{"Tile.first.reject", "[].reject"} {
		source := "class Tile < ActiveRecord::Base; end\nclass MarksController < ActionController::API\ndef show; render json: [" + expr + "]; end\nend"
		code, err := compiler.CompileRoutes(map[string]string{"marks.rb": source}, map[string]string{"marks#show": "MarksController"})
		if expr == "Tile.first.reject" && (err != nil || code == "") {
			t.Fatalf("expected the record column to be readable: %v", err)
		}
		if expr == "[].reject" && (err == nil || code != "") {
			t.Fatal("accepted a blockless iterator on an array")
		}
	}
}
