package flows_test

import (
	"strings"
	"testing"
)

const nestedRanges = `package main
import (
 "encoding/json"
 "fmt"
 "net/http"
 "net/http/httptest"
 "os"
 "strings"
)
func list(w http.ResponseWriter,r *http.Request) {
 items:=[]string{}
 for _, group := range []string{"x","y"} {
   for i, value := range strings.Fields(r.Header.Get("X-Items")) {
     if value=="stop" {
       http.Error(w,"stopped",409)
       return
     }
     items=append(items, fmt.Sprintf("%s%d:%s",group,i,value))
   }
 }
 fmt.Fprint(w,strings.Join(items,","))
}
func main(){
 m:=http.NewServeMux()
 m.HandleFunc("GET /list",list)
 m.HandleFunc("POST /list",list)
 for _,method:=range []string{"GET","POST"}{
  for _,input:=range []string{"","blue sun","a stop c","stop","a a b"}{
   r:=httptest.NewRequest(method,"/list",nil)
   r.Header.Set("X-Items",input)
   w:=httptest.NewRecorder()
   m.ServeHTTP(w,r)
   json.NewEncoder(os.Stdout).Encode([]any{method,input,w.Code,w.Body.String()})
  }
 }
}
`

func TestNestedRangesReturnFromHandler(t *testing.T) {
	report, replies := scan(t, nestedRanges)
	if len(report.Flows) != 2 || len(report.Issues) != 0 {
		t.Fatal(report)
	}
	for _, f := range report.Flows {
		loop := f.Steps[1]
		if loop.Op != "range" || loop.Range.Strings == nil || len(*loop.Range.Strings) != 2 ||
			loop.Then[0].Op != "range" || loop.Then[0].Range.Index != "i" || loop.Then[0].Range.Value != "value" ||
			loop.Then[0].Range.Strings != nil || len(f.Hooks) != 6 {
			t.Fatal(f)
		}
	}
	compare(t, report, replies, nestedRanges, nestedRunner)
}

func TestRangeBoundsAndBindings(t *testing.T) {
	for _, body := range []string{
		"for _,v = range rows {save(v)}",
		"for _,v := range rows {v = other; save(v)}",
		"for _,v := range rows {save(&v)}",
		"for _,v := range rows {if v {continue};save(v)}",
		"for _,v := range rows {if v {break};save(v)}",
		"var stream chan int;for v:=range stream {save(v)}",
		strings.Repeat("for _,v:=range values {", 25) + "save(v)" + strings.Repeat("}", 25),
	} {
		r, _ := scan(t, one(body+";w.WriteHeader(204)"))
		if len(r.Flows) != 0 || len(r.Issues) != 1 {
			t.Fatal(body, r)
		}
	}
	for _, source := range []string{`[]string{1:"value"}`, `[]string{get()}`, `[]string{"\xff"}`} {
		r, _ := scan(t, one("for _,v:=range "+source+" {save(v)};w.WriteHeader(204)"))
		if len(r.Flows) != 1 || r.Flows[0].Hooks[0].Kind != "range" {
			t.Fatal(source, r)
		}
	}
	r, _ := scan(t, one("for _,v:=range []string{} {save(v)};w.WriteHeader(204)"))
	if len(r.Flows) != 1 || r.Flows[0].Steps[0].Range.Strings == nil {
		t.Fatal(r)
	}
}

const nestedRunner = `
require_relative "flows/flows"
plans=JSON.parse(File.read("report.json")).fetch("flows")
plans.each do |plan|
  key=plan.fetch("binding")
  outer=plan.fetch("steps")[1].fetch("key")
  setup,inner,condition,stop,add,finish=plan.fetch("hooks").map{|h|h.fetch("key")}
  trace=[]
  hooks={
    setup=>->(_env,state){state[:items]=[]},
    inner=>->(env,state){ShiftedFlows.indexed(env.fetch("items").split)},
    condition=>->(_env,state){
      pair=ShiftedFlows.item(state,inner)
      trace << pair.last
      pair.last=="stop"
    },
    stop=>->(*){[409,{},["stopped\n"]]},
    add=>->(_env,state){
      i,v=ShiftedFlows.item(state,inner)
      group=ShiftedFlows.item(state,outer).last
      state[:items] << "#{group}#{i}:#{v}"
    },
    finish=>->(_env,state){
      abort "range state leaked" unless state.keys==[:items]
      [200,{},[state.fetch(:items).join(",")]]
    }
  }
  app=ShiftedFlows.bind(key,hooks)
  File.foreach("expected.jsonl") do |line|
    method,input,code,body=JSON.parse(line)
    next unless key.first==method
    trace.clear
    status,_,chunks=app.call({"items"=>input})
    abort "mismatch" unless status==code && chunks.join==body
    abort "late call" if code==409 && trace!=input.split.take_while{|s|s!="stop"}+["stop"]
  end
  trace.clear
  [nil,false,{},[[0,"ok"],[1]]].each do |pairs|
    app=ShiftedFlows.bind(key,hooks.merge(inner=>->(*){pairs}))
    abort "invalid pairs" unless app.call({}).first==501 && trace.empty?
  end
  hooks.each_key do |missing|
    app=ShiftedFlows.bind(key,hooks.except(missing))
    abort "missing" unless app.call({}).first==501 && trace.empty?
  end
end
`

func TestRangeCountersUseBindings(t *testing.T) {
	for _, op := range []string{"++", "--", " = 42"} {
		for _, shadow := range []bool{false, true} {
			body := "n:=0;i" + op + ";n++;save(n)"
			if shadow {
				body = "i:=0;i" + op
			}
			r, _ := scan(t, one(`for i:=range []string{"x"}{if i==0{`+body+`;save(i)}};w.WriteHeader(204)`))
			if (len(r.Flows) == 1) != shadow {
				t.Fatal(op, shadow, r)
			}
		}
	}
}
