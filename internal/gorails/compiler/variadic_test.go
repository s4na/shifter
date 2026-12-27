package compiler

import (
	"testing"

	"github.com/s4na/shifter/internal/gorails/program"
)

func TestVariadicSliceArguments(t *testing.T) {
	code, err := Compile(map[string]string{"palette.go": `package main
import ("fmt"; "net/http"; "strings")
func mount() {
 http.HandleFunc("GET /palette",func(w http.ResponseWriter,r *http.Request) { exercise() })
}
func count(bs ...byte) int { return len(bs) }
func absent(bs ...byte) bool { return bs == nil }
func add(bs ...byte) byte { return bs[0] + bs[1] }
func suffix(bs ...uint8) string { return string(append(bs, '!')) }
func items(xs ...any) int { return len(xs) }
func words(xs ...string) string {
 if xs == nil { return "absent" }
 xs[0] = "new"
 return strings.Join(xs, "/")
}
type counter struct{}
func (counter) sum(start int, bs ...byte) int {
 for _, b := range bs { start += int(b) }
 return start
}
func exercise() []any {
 var empty []byte
 var missing []string
 labels := []string{"old","two"}
 raw := []byte{255,2}
 change := func(xs ...byte) { xs[0] += xs[1] }
 change(raw...)
 n := 0
 next := func() []byte { n++; return []byte("ab") }
 seen := count(next()...)
 joined := words(labels...)
 return []any{
  count([]byte("ab")...), count([]byte("雪")...), count(empty...), count(),
  absent(), absent(empty...), absent([]byte{}...), seen, n,
  add([]byte{255, 2}...), add(255,2), raw[0], counter{}.sum(1, []byte("雪")...),
  suffix([]byte("海")...), suffix(65,66), suffix(),
  joined, labels[0], words(missing...), items(raw), items([]any{false,nil}...),
  fmt.Sprintf("%s:%d", []any{"tone",7}...), string(append(raw, 'a')),
 }
}`})
	if err != nil {
		t.Fatal(err)
	}
	runSynthetic(t, string(program.Files()["dispatch.rb"])+"\n"+code, `
class ShiftedProgram
  Mux = Class.new(Hash)
end
result = ShiftedProgram.new.global("exercise").call
expected = [2,3,0,0,true,true,false,2,1,1,1,1,559,"海!","AB!","!","new/two","new","absent",1,2,"tone:7","\x01\x02a"]
raise result.inspect unless result == expected
print "ok"
`, "ok")
}
