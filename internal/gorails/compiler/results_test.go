package compiler

import (
	"testing"

	"github.com/s4na/shifter/internal/gorails/program"
)

func TestSingleCallArguments(t *testing.T) {
	code, err := Compile(map[string]string{"points.go": `package main
import ("net/http"; "strconv")
func mount() {
 http.HandleFunc("GET /points",func(w http.ResponseWriter,r *http.Request){exercise()})
}
func pair()(x,y int){return 2,3}
func sum(a,b int)int{return a+b}
func items()[]int{return []int{8,9}}
func extend()([]int,int){return []int{6},7}
func number(v int, err error)int{if err!=nil{return -1};return v}
func exercise()(int,int,int,int,int){
 local:=func()(int,int){return 3,4}
 return sum(pair()),sum(local()),len(items()),number(strconv.Atoi("12")),append(extend())[1]
}`})
	if err != nil {
		t.Fatal(err)
	}
	runSynthetic(t, string(program.Files()["dispatch.rb"])+"\n"+code, `
class ShiftedProgram
 Mux = Class.new(Hash)
end
print ShiftedProgram.new.global("exercise").call.join(",")
`, "5,7,2,12,7")
}
