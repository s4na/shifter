package compiler

import (
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/gorails/program"
)

func TestSplitPreservesGoStringBytes(t *testing.T) {
	code, err := Compile(map[string]string{"split.go": `package main
import ("strings"; "net/http")
func mount() {
 http.HandleFunc("GET /pieces", func(w http.ResponseWriter, r *http.Request) {
  split(r.Host, ".")
 })
}
func split(text, separator string) []string {
 return strings.Split(text, separator)
}`})
	if err != nil {
		t.Fatal(err)
	}
	// Encode the inputs and individual pieces as hex to avoid replacing
	// invalid UTF-8 at the test's JSON boundary.
	var inputs [][2]string
	var expected [][]string
	for _, pair := range [][2]string{
		{"ab", ""}, {"", ","}, {"", ""}, {",,", ","}, {"one,,two,", ","},
		{" a  b\tc ", " "}, {"aaaa", "aa"}, {"a.*b.*", ".*"},
		{"雪🌱e\u0301", ""}, {"雪木雪", "雪"}, {"雪", "\x9b"},
		{"\xff\x80A\xc0\xaf\xe2\x82", ""}, {"\x80\xff\x00\xff", "\xff"},
	} {
		s, sep := pair[0], pair[1]
		inputs = append(inputs, [2]string{hex.EncodeToString([]byte(s)), hex.EncodeToString([]byte(sep))})
		parts := []string{}
		for _, part := range strings.Split(s, sep) {
			parts = append(parts, hex.EncodeToString([]byte(part)))
		}
		expected = append(expected, parts)
	}
	data, _ := json.Marshal(inputs)
	want, _ := json.Marshal(expected)
	runSynthetic(t, string(program.Files()["dispatch.rb"])+"\n"+code, `
class ShiftedProgram
  Mux = Class.new(Hash)
end
split = ShiftedProgram.new.global("split")
results = JSON.parse('`+string(data)+`').map do |pair|
  args = pair.map { |hex| [hex].pack("H*").force_encoding(Encoding::UTF_8) }
  parts = split.call(*args)
  raise unless parts.all? { |piece| piece.encoding == Encoding::UTF_8 }
  parts.map { |piece| piece.unpack1("H*") }
end
print JSON.generate(results)
`, string(want))
}
