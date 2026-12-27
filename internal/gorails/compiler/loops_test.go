package compiler

import (
	"testing"

	"github.com/s4na/shifter/internal/gorails/program"
)

func TestForIterationBindings(t *testing.T) {
	code, err := Compile(map[string]string{"turns.go": `package main
import "net/http"

func mount() {
 http.HandleFunc("GET /turns", func(w http.ResponseWriter,r *http.Request) {
  save := func(int) {}
  body(save)
  counter(save)
  shared(save)
  nested(save)
  rows(save)
  propagate(func(){})
 })
}
func body(save func(int)) int {
 i := 0
 for i < 3 {
  n := i
  defer func(){ save(10*n + i) }()
  i++
 }
 return i
}
func counter(save func(int)) int {
 visits := 0
 for i := 0; i < 9; i++ {
  visits++
  if visits > 9 { return -1 }
  defer func(){save(i)}()
  if i == 1 {
   i++
   continue
  }
  if i == 4 {break}
 }
 return visits
}
func shared(save func(int)) int {
 i := 0
 for i = 0; i < 6; i++ {
  defer func(){save(i)}()
  if i == 2 {return i}
 }
 return -1
}
func nested(save func(int)) int {
 for i,j := 0,10; i < 3; i,j = i+1,j+10 {
  for k := 0; k < 2; {
   defer func(){save(100*i+j+k)}()
   k++
  }
 }
 return 1
}
type step struct{ Value int }
func rows(save func(int)) int {
 for s := (step{}); s.Value < 3; s.Value++ {
  defer func(){save(s.Value)}()
 }
 return 2
}
func propagate(f func()) {
 for { f(); break }
}
`})
	if err != nil {
		t.Fatal(err)
	}
	runSynthetic(t, string(program.Files()["dispatch.rb"])+"\n"+code, `
require "timeout"
class ShiftedProgram
  Mux = Class.new(Hash)
end
compiled = ShiftedProgram.new
Timeout.timeout(3) do
  {
    "body" => [3, [23, 13, 3]],
    "counter" => [4, [4, 3, 2, 0]],
    "shared" => [2, [2, 2, 2]],
    "nested" => [1, [232, 231, 122, 121, 12, 11]],
    "rows" => [2, [2, 1, 0]]
  }.each do |name, expected|
    calls = []
    value = compiled.global(name).call(->(n) { calls << n })
    raise [name, value, calls].inspect unless [value, calls] == expected
  end
  begin
    compiled.global("propagate").call(-> { raise StopIteration })
    raise "swallowed an error from the loop body"
  rescue StopIteration
    print "ok"
  end
end
`, "ok")
}
