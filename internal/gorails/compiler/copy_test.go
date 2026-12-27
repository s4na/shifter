package compiler

import "testing"

func TestAnonymousStructValueCopies(t *testing.T) {
	code, err := Compile(map[string]string{"copy.go": `package main
import "net/http"
func mount() {
 http.HandleFunc("GET /copy",func(w http.ResponseWriter,r *http.Request){exercise()})
}
func change(i struct{N int}) { i.N = 8 }
func exercise() (int,int) {
 a:=struct{N int}{N:1}
 b:=a
 b.N=2
 change(a)
 return a.N,b.N
}`})
	if err != nil {
		t.Fatal(err)
	}
	runSynthetic(t, code, `
class ShiftedProgram
 def register(owner,name,body)
  (@methods ||= {})[name]=body
 end
 def global(name); @methods.fetch(name); end
 def put(o,k,v); write_field(o,k,v); end
 def get(o,k); read_field(o,k); end
 def run
  initialize_types
  print global("exercise").call.join(",")
 end
end
ShiftedProgram.new.run
`, "1,2")
}
