package compiler

import (
	"testing"

	"github.com/s4na/shifter/internal/gorails/program"
)

func TestLocalFunctionResultCopies(t *testing.T) {
	code, err := Compile(map[string]string{"local.go": `package main
import "net/http"
type Item struct{ N int }
func (i Item) Number() int { return i.N }
func mount() {
 http.HandleFunc("GET /local",func(w http.ResponseWriter,r *http.Request){exercise()})
}
func use(f func() Item) int {
 a := f()
 b := a
 b.N = 8
 return a.Number()
}
func exercise() (int,int,int,int,int,int) {
 f := func() Item { return Item{N:1} }
 a := f()
 b := a
 b.N = 9
 var alias = f
 c := alias()
 d := c
 d.N = 7
 pair := func()(x,y Item){return Item{N:3},Item{N:4}}
 _,e := pair()
 g := e
 g.N = 6
 return a.N,b.N,use(f),c.Number(),e.N,f().Number()
}`})
	if err != nil {
		t.Fatal(err)
	}
	runSynthetic(t, string(program.Files()["dispatch.rb"])+"\n"+code, `
class ShiftedProgram
 Mux = Class.new(Hash)
end
print ShiftedProgram.new.global("exercise").call.join(",")
`, "1,9,1,1,4,1")
}
