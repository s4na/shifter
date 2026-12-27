package values

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"
)

func TestRuneSlicesMatchGo(t *testing.T) {
	var inputs []string
	var expected []any
	for _, s := range []string{
		"雪", "", "火\u0301😀\x00a", "\xffb\xe2\x82z\xf0\x9f", "\xed\xa0\x80\xe0\x80\x80",
	} {
		inputs = append(inputs, fmt.Sprintf("%x", s))
		pairs := [][2]int{}
		for i, r := range s {
			pairs = append(pairs, [2]int{i, int(r)})
		}
		expected = append(expected, []any{[]rune(s), []int32(s), pairs, string([]rune(s))})
	}
	bad := []rune{-1, 0xd800, 0xdfff, 0x110000, 0x10ffff, '月'}
	expected = append(expected, string(bad))
	want, err := json.Marshal(expected)
	if err != nil {
		t.Fatal(err)
	}
	samples, err := json.Marshal(inputs)
	if err != nil {
		t.Fatal(err)
	}
	got := runRuby(t, `
class ShiftedProgram
  def example(inputs)
    @types = {"Letters" => "[]int32"}
    first = cast("[]rune", "雪")
    raise unless first.length == 1 && cast("int", index(first, 0)) == 38634
    raise unless check_type(first, "[]int32").last
    raise unless cast("[]int32", nil).nil? && cast("string", zero("[]rune")) == ""
    copy = cast("Letters", "雪")
    store(copy, 0, 0x6708)
    raise unless copy.type == "Letters" && cast("string", copy) == "月"
    raise unless cast("string", first) == "雪" && cast("[]byte", "雪").bytesize == 3

    results = inputs.map do |hex|
      text = cast("string", [hex].pack("H*"))
      a, b = cast("[]rune", text), cast("[]int32", text)
      raise unless a.type == "[]rune" && b.type == "[]int32"
      raise unless cast("string", a) == cast("string", b)
      [a, b, pairs(text).to_a, cast("string", a)]
    end
    invalid = literal("[]rune", [-1, 0xd800, 0xdfff, 0x110000, 0x10ffff, 0x6708].map { |n| [nil, n] })
    results << cast("string", invalid)
    print JSON.generate(results)
  end
end
ShiftedProgram.new.example(`+string(samples)+`)
`)
	if !bytes.Equal(got, want) {
		t.Fatalf("Ruby %s, Go %s", got, want)
	}
}
