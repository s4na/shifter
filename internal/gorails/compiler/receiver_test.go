package compiler

import (
	"testing"

	"github.com/s4na/shifter/internal/gorails/program"
)

func TestReceiverStorage(t *testing.T) {
	code, err := Compile(map[string]string{"piece.go": `package main
import "net/http"
type Piece struct { N int }
func (p *Piece) Reset(n int) { *p = Piece{N:n} }
func (p Piece) Count() int { return p.N }
func mount() {
 http.HandleFunc("GET /piece", func(w http.ResponseWriter,r *http.Request){exercise()})
}
func exercise() (int,int,int,int) {
 p := &Piece{N:1}
 p.Reset(2)
 v := Piece{N:3}
 v.Reset(4)
 list := []Piece{{N:5}}
 list[0].Reset(6)
 count := p.Count
 reset := v.Reset
 reset(7)
 p.Reset(8)
 return count(),p.N,v.N,list[0].N
}`})
	if err != nil {
		t.Fatal(err)
	}
	runSynthetic(t, string(program.Files()["dispatch.rb"])+"\n"+code, `
class ShiftedProgram
 Mux = Class.new(Hash)
end
print ShiftedProgram.new.global("exercise").call.join(",")
`, "2,8,7,6")
}
