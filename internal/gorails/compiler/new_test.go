package compiler

import "testing"

func TestNewAllocatesTypedReferences(t *testing.T) {
	code, err := Compile(map[string]string{"cell.go": `package main
import "net/http"

func mount() {
 http.HandleFunc("GET /cell", func(w http.ResponseWriter, r *http.Request) {
  cells()
 })
}

func cells() (int, *int, *int, *[]string, **int) {
 p := new(int)
 alias := p
 *alias = 7
 other := new(int)
 names := new([]string)
 address := new(*int)
 *address = p
 return *p, p, other, names, address
}
`})
	if err != nil {
		t.Fatal(err)
	}
	runSynthetic(t, code, `
class ShiftedProgram
 def register(owner, name, body)
  @cells = body if owner.empty? && name == "cells"
 end
 def run
  initialize_types
  n, p, other, names, address = @cells.call
  raise unless [p, other, names, address].all? { |x| x.is_a?(Ref) }
  raise unless [p.type, other.type, names.type, address.type] == ["int", "int", "[]string", "*int"]
  raise unless names.read.call.nil? && address.read.call.equal?(p)
  raise unless other.read.call == 0
  other.write.call(5)
  print [n, p.read.call, other.read.call].join(",")
 end
end
ShiftedProgram.new.run
`, "7,7,5")
}
