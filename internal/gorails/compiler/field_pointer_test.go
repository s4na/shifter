package compiler

import (
	"testing"

	"github.com/s4na/shifter/internal/gorails/program"
)

func TestFieldPointerStorage(t *testing.T) {
	const source = `package main
import "net/http"
type Score struct { N int }
type Group struct { Value Score; Link *Score }
type Embedded struct { *Score }
func mount() {
 http.HandleFunc("GET /score",func(w http.ResponseWriter,r *http.Request){exercise()})
}
func exercise() (int,int,int) {
`
	for _, tc := range []struct{ name, body, want string }{
		{"value", `
 s := Score{N:1}
 p := &s.N
 s = Score{N:2}
 read := *p
 *p = 3
 value := s.N
 s,s.N = Score{N:4},5
 return read,value,*p
`, "2,3,5"},
		{"nested", `
 s := Score{N:1}
 group := Group{Value:Score{N:2}, Link:&s}
 nested := &group.Value.N
 link := &group.Link
 target := &group.Link.N
 group = Group{Value:Score{N:3}, Link:&Score{N:4}}
 *nested = 5
 *link = &Score{N:6}
 *target = 7
 return group.Value.N,group.Link.N,s.N
`, "5,6,7"},
		{"pointer", `
 current := &Score{N:1}
 original := current
 field := &current.N
 current = &Score{N:2}
 *original = Score{N:3}
 *field = 4
 value := original.N
 embedded := Embedded{Score:original}
 through := &embedded.N
 embedded.Score = current
 *through = 5
 return value,original.N,embedded.N
`, "4,5,2"},
		{"slice", `
 scores := []Score{{N:1}}
 calls := 0
 index := func() int { calls++; return 0 }
 saved := &scores[index()].N
 scores[0] = Score{N:2}
 items := scores
 scores = []Score{{N:3}}
 *saved = 4
 return calls,items[0].N,scores[0].N
`, "1,4,3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, err := Compile(map[string]string{"score.go": source + tc.body + "}"})
			if err != nil {
				t.Fatal(err)
			}
			runSynthetic(t, string(program.Files()["dispatch.rb"])+"\n"+code, `
class ShiftedProgram
 Mux = Class.new(Hash)
end
print ShiftedProgram.new.global("exercise").call.join(",")
`, tc.want)
		})
	}
}
