package compiler

import (
	"testing"

	"github.com/s4na/shifter/internal/gorails/program"
	"github.com/s4na/shifter/internal/gorails/values"
	"github.com/s4na/shifter/internal/gorails/web"
)

func TestDecoderEOFComparison(t *testing.T) {
	code, err := Compile(map[string]string{"sequence.go": `package main
import ("encoding/json"; "errors"; "io"; "net/http")
func mount() {
 http.HandleFunc("POST /sequence", func(w http.ResponseWriter, r *http.Request) {
  readPair(r.Body)
 })
}
func readPair(body io.Reader) (int, int, bool, bool) {
 decoder := json.NewDecoder(body)
 var a, b int
 if decoder.Decode(&a) != nil || decoder.Decode(&b) != nil {
  return a, b, false, false
 }
 err := decoder.Decode(&a)
 return a, b, err == io.EOF, errors.Is(err, io.EOF)
}`})
	if err != nil {
		t.Fatal(err)
	}
	support := string(program.Files()["dispatch.rb"]) + "\n" + string(values.Files()["values_json.rb"]) +
		"\n" + string(web.Files()["lib/rack.rb"]) + "\n" + string(web.Files()["lib/http.rb"]) + "\n"
	runSynthetic(t, support+code, `
read = ShiftedProgram.new.global("readPair")
["1 2", "3 4 [", "5 6 7"].each do |input|
  puts read.call(StringIO.new(input)).join(",")
end
`, "1,2,true,true\n3,4,false,false\n7,6,false,false\n")
}
