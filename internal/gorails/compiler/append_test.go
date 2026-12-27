package compiler

import "testing"

func TestAppendSliceExpansion(t *testing.T) {
	code, err := Compile(map[string]string{"ink.go": `package main
import "net/http"

func mount() {
 http.HandleFunc("GET /ink", func(w http.ResponseWriter, r *http.Request) {
  samples()
 })
}

func samples() (string, []byte, []byte, []byte, []byte, []byte, []byte, []string, [][]byte, []int, []int) {
 left, right := []byte("a"), []byte("b")
 var empty []byte
 var words []string
 var numbers []int
 var lines [][]byte
 fromNil := append([]byte(nil), empty...)
 return string(append(left, right...)),
  append(left, "雪"...),
  append(empty, []byte("雨")...),
  append(fromNil, 255, 0),
  append(empty, ""...),
  append([]byte{}, empty...),
  append(left, left...),
  append(words, []string{"雨","雪"}...),
  append(lines, right),
  append(numbers, []int{}...),
  append([]int{5}, []int{7,9}...)
}
`})
	if err != nil {
		t.Fatal(err)
	}
	runSynthetic(t, code, `
class ShiftedProgram
 def register(owner, name, body)
  @samples = body if owner.empty? && name == "samples"
 end
 def run
  initialize_types
  text, suffix, fresh, binary, absent, empty, repeated, words, lines, missing, numbers = @samples.call
  raise unless text == "ab" && suffix == "a雪".b && fresh == "雨".b
  raise unless binary.bytes == [255,0] && repeated == "aa".b
  raise unless absent.nil? && empty == "".b && missing.nil?
  raise unless words == ["雨","雪"] && lines == ["b".b] && numbers == [5,7,9]
  print "ok"
 end
end
ShiftedProgram.new.run
`, "ok")
}
