package compiler

import (
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/gorails/program"
)

const arrayMount = `package main
import "net/http"
func mount() {
 http.HandleFunc("GET /arrays",func(w http.ResponseWriter,r *http.Request){exercise()})
}
`

func TestFixedArrayCopies(t *testing.T) {
	code, err := Compile(map[string]string{"array.go": arrayMount + `
type Entry struct { N int }
type Groups [4][]Entry
type Ledger struct { Buckets Groups }
func edit(x [2]int) { x[1]=20 }
func exercise() (int,int,int,int,int,int,int,int,int,int,int,int,int) {
 a:=[2]int{1,2}
 b:=a
 b[0]=9
 edit(a)
 total:=0
 for _,n:=range a {
  a[1]=30
  total+=n
 }
 first:=a[0]
 ptr:=&a[0]
 a=[2]int{4,5}
 *ptr=6
 var matrix [2][2]int
 matrix[0][1]=11
 other:=matrix
 other[0][1]=22
 g:=Groups{1:{{N:12}}, {{N:13}}}
 h:=g
 h[1][0].N=14
 h[2]=[]Entry{{N:15}}
 x:=Ledger{Buckets:g}
 y:=x
 y.Buckets[2]=nil
 return first,b[0],total,a[0],a[1],matrix[0][1],other[0][1],len(g),len(g[0]),g[1][0].N,g[2][0].N,len(x.Buckets[2]),len([0]int{})
}`})
	if err != nil {
		t.Fatal(err)
	}
	runSynthetic(t, string(program.Files()["dispatch.rb"])+"\n"+code, `
class ShiftedProgram
 Mux = Class.new(Hash)
end
print ShiftedProgram.new.global("exercise").call.join(",")
`, "1,9,3,6,5,11,22,4,0,14,13,1,0")
}

func TestFixedArrayRejections(t *testing.T) {
	for _, tt := range []struct {
		name, body, reason string
	}{
		{"inferred", "_ = [...]int{1}", "unsupported fixed array size"},
		{"hex", "var a [0x02]int; _ = a", "unsupported fixed array size"},
		{"octal", "var a [010]int; _ = a", "unsupported fixed array size"},
		{"computed", "var a [2+1]int; _ = a", "unsupported fixed array size"},
		{"large", "_ = [4097]int{}", "unsupported fixed array size"},
		{"nested", "_ = [4096][2]int{}", "unsupported fixed array size"},
		{"named", "_ = [2049]Pair{}", "unsupported fixed array size"},
		{"record", "_ = [1025]Grid{}", "unsupported fixed array size"},
		{"key", "_ = [2]int{2:1}", "invalid fixed array indices"},
		{"implicit", "_ = [2]int{1:1,2}", "invalid fixed array indices"},
		{"duplicate", "_ = [2]int{1:1,1:2}", "invalid fixed array indices"},
		{"map", "_ = map[Pair]int{}", "unsupported array map key"},
		{"make", "_ = make(Pair,2)", "cannot make an array"},
		{"slice", "a:=Pair{}; _ = a[:]", "unsupported expression"},
		{"conversion", "_ = [2]int([]int{1,2})", "unsupported array conversion"},
		{"named_conversion", "_ = Pair([]int{1,2})", "unsupported array conversion"},
		{"pointer_range", "for range (&Pair{}) {}", "unsupported pointer array range"},
		{"ambiguous", "a:=[]Pair{}; _ = len(a[len(a)])", "ambiguous constant array length"},
		{"pointer_length", "_ = len(new(Pair))", "unsupported pointer array length"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			code, err := Compile(map[string]string{"array.go": arrayMount + `
type Pair [2]int
type Grid struct{ Left, Right Pair }
func exercise(){ ` + tt.body + ` }`})
			if err == nil || !strings.Contains(err.Error(), tt.reason) || code != "" {
				t.Fatalf("want %q and no output, got %v and %d bytes", tt.reason, err, len(code))
			}
		})
	}
}

func TestConstantArrayLength(t *testing.T) {
	code, err := Compile(map[string]string{"example.go": arrayMount + `
type Pair [2]int
func next(count *int) Pair { *count += 1; return Pair{} }
func exercise() (int, int, int, int, int) {
 var rows []Pair
 var ptr *Pair
 n, calls := 0, 0
 for i := range rows[int(0)] { n += i + 1 }
 for range *ptr { n++ }
 for i, _ := range next(&calls) { n += i }
 return len(rows[0]), len(*ptr), n, len(next(&calls)), calls
}`})
	if err != nil {
		t.Fatal(err)
	}
	runSynthetic(t, string(program.Files()["dispatch.rb"])+"\n"+code, `
class ShiftedProgram
 Mux = Class.new(Hash)
end
print ShiftedProgram.new.global("exercise").call.join(",")
`, "2,2,6,2,2")
}
