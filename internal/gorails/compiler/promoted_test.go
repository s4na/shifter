package compiler

import (
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/gorails/program"
)

func TestPromotedFieldsCopyValuesAndSharePointers(t *testing.T) {
	code, err := Compile(map[string]string{"counter.go": `package main
import "net/http"
type Counter struct{ N int }
type Entry struct{ Value Counter; Link *Counter }
type Group struct{ *Entry }
type Table struct{ Group }
func mount() {
 http.HandleFunc("GET /counter",func(w http.ResponseWriter,r *http.Request){exercise()})
}
func exercise() (int,int,int) {
 entry := &Entry{Value:Counter{N:1}, Link:&Counter{N:3}}
 table := &Table{Group:Group{Entry:entry}}
 local := table.Value
 shared := table.Link
 local.N = 2
 shared.N = 4
 return table.Value.N,local.N,table.Link.N
}`})
	if err != nil {
		t.Fatal(err)
	}
	runSynthetic(t, string(program.Files()["dispatch.rb"])+"\n"+code, `
class ShiftedProgram
 Mux = Class.new(Hash)
end
print ShiftedProgram.new.global("exercise").call.join(",")
`, "1,2,4")
}

func TestRejectAmbiguousPromotedField(t *testing.T) {
	code, err := Compile(map[string]string{"ambiguous.go": `package main
import "net/http"
type Base struct{ Value int }
type Left struct{ Base }
type Right struct{ *Base }
type Both struct{ Left; Right }
func mount() {
 http.HandleFunc("GET /ambiguous",func(w http.ResponseWriter,r *http.Request){
  var b Both
  x := b.Value
  w.WriteHeader(x)
 })
}`})
	if err == nil || code != "" || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected ambiguous selector rejection, got %v, %q", err, code)
	}
}
