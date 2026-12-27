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

func TestAddressedLiteralsKeepWritableStorage(t *testing.T) {
	code, err := Compile(map[string]string{"literal.go": `package main
import "net/http"
type Item struct { N int }
func mount() {
 http.HandleFunc("GET /literal",func(w http.ResponseWriter,r *http.Request){exercise()})
}
func exercise() (*Item, *Item, *[]int, *map[string]int) {
 p := &Item{N:1}
 alias := p
 *alias = Item{N:2}
 nested := []*Item{{N:3}}
 *nested[0] = Item{N:4}
 ns := &[]int{5}
 *ns = []int{6}
 m := &map[string]int{"n":7}
 *m = map[string]int{"n":8}
 return p, nested[0], ns, m
}`})
	if err != nil {
		t.Fatal(err)
	}
	runSynthetic(t, code, `
class ShiftedProgram
 def register(owner, name, body)
  @sample = body if name == "exercise"
 end
 def run
  initialize_types
  a,b,s,m = @sample.call
  raise unless [a,b,s,m].map(&:type) == ["Item","Item","[]int","map[string]int"]
  print [deref(a).fields["N"],deref(b).fields["N"],deref(s)[0],deref(m)["n"]].join(",")
 end
end
ShiftedProgram.new.run
`, "2,4,6,8")
}
