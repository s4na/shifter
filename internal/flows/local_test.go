package flows_test

import (
	"strings"
	"testing"
)

const localSource = `package main
import(
 "net/http"
 "net/http/httptest"
 "os"
 "encoding/json"
 "fmt"
)
var calls []string
func quote(w http.ResponseWriter,r *http.Request){
 labels:=map[string]string{"stamp":r.Header.Get("X-Stamp")}
 read:=func(k string)(string,bool){
   calls=append(calls,k)
   v,found:=labels[k]
   return v,found
 }
 stamp,ok:=read("st"+"amp")
 _,extra:=read("#{fail}")
 i:=len("印")
 for i<len(stamp)&&stamp[i]>='0'&&stamp[i]<='9'{i++}
 fmt.Fprintf(w,"%v %v %d",ok,extra,i)
}
func main(){
 m:=http.NewServeMux()
 m.HandleFunc("GET /quote",quote)
 for _,s:=range []string{"印","印09","印30px","印４","印/9","印0:","印706印"}{
    calls=nil
    w:=httptest.NewRecorder()
    r:=httptest.NewRequest("GET","/quote",nil)
    r.Header.Set("X-Stamp",s)
    m.ServeHTTP(w,r)
    json.NewEncoder(os.Stdout).Encode([]any{s,w.Code,w.Body.String(),calls})
 }
}
`

func TestLocalCallsAndDigitScan(t *testing.T) {
	report, replies := scan(t, localSource)
	if len(report.Flows) != 1 || len(report.Issues) != 0 {
		t.Fatal(report)
	}
	f := report.Flows[0]
	if len(f.Hooks) != 5 || len(f.Steps) != 7 || f.Steps[1].Op != "lookup" ||
		f.Steps[2].Op != "lookup_value" || f.Steps[3].Op != "lookup_value" || f.Steps[5].Op != "digits" {
		t.Fatal(f)
	}
	ref := f.Steps[2].Lookup
	if ref == nil || ref.Declaration != f.Steps[1].Key || ref.Argument != "stamp" || ref.Value != "stamp" || ref.Found != "ok" {
		t.Fatal(ref)
	}
	compare(t, report, replies, localSource, localRunner)
}

func TestTwoLookupsAndAByteSlice(t *testing.T) {
	report, _ := scan(t, one(`
        first:=func(k string)(string,bool){return k,true}
        second:=func(k string)(string,bool){return "",false}
        a,_:=second("x")
        b,_:=first("x")
        raw:=[]byte(a+b)
        i:=0
        for i<len(raw)&&raw[i]>=48&&raw[i]<=57{i++}
        finish(w,i)
    `))
	if len(report.Flows) != 1 {
		t.Fatal(report)
	}
	steps := report.Flows[0].Steps
	if len(steps) != 7 || steps[2].Lookup.Declaration != steps[1].Key || steps[3].Lookup.Declaration != steps[0].Key {
		t.Fatal(steps)
	}
}

func TestOnlyDirectLocalCallsAndGuardedByteScans(t *testing.T) {
	for _, change := range [][2]string{
		{"string,bool", "string,int"},
		{"read(\"st\"+\"amp\")", "read(dynamic)"},
		{"read(\"st\"+\"amp\")", `read("\xff")`},
		{"stamp,ok:=", "alias:=read; stamp,ok:="},
		{"stamp,ok:=", "var ok bool; stamp,ok:="},
		{"v,found:=", "w.WriteHeader(404); v,found:="},
		{"v,found:=", "log(r); v,found:="},
		{"v,found:=", "go log(k); v,found:="},
		{`stamp,ok:=read("st"+"amp")`, `raw,ok:=read("st"+"amp"); stamp:=[]rune(raw)`},
		{"i<len(stamp)", "i<=len(stamp)"},
		{"i<len(stamp)", "i<len(other)"},
		{"stamp[i]>=", "stamp[i+1]>="},
		{"stamp[i]<=", "other[i]<="},
		{"'9'", "':'"},
		{"i++", "i--"},
		{"i++", "i++; log(i)"},
		{`for i<len(stamp)&&stamp[i]>='0'&&stamp[i]<='9'{i++}`, `if ok { for i<len(stamp)&&stamp[i]>='0'&&stamp[i]<='9'{i++} }`},
	} {
		src := strings.Replace(localSource, change[0], change[1], 1)
		report, _ := scan(t, src)
		if len(report.Flows) != 0 || len(report.Issues) != 1 {
			t.Fatal(change, report)
		}
	}
}

const localRunner = `
require_relative "flows/flows"
plan = JSON.parse(File.read("report.json")).fetch("flows").first
key = plan.fetch("binding")
labels, read, start, scan, finish = plan.fetch("hooks").map { |h| h.fetch("key") }
_, _, stamp, extra = plan.fetch("steps").map { |s| s.fetch("key") }
trace = []
hooks = {
  labels => ->(env, state) { state[:labels] = {"stamp" => env.fetch("HTTP_X_STAMP")} },
  read => ->(_, state) {
    values = state.fetch(:labels)
    ->(name) { trace << name; [values.fetch(name, ""), values.key?(name)] }
  },
  start => ->(_, state) { state[:start] = "印".bytesize },
  scan => ->(_, state) { [ShiftedFlows.value(state, stamp).first, state.fetch(:start)] },
  finish => ->(_, state) {
    fields = [ShiftedFlows.value(state, stamp).last, ShiftedFlows.value(state, extra).last, ShiftedFlows.value(state, scan)]
    [200, {}, [fields.join(" ")]]
  }
}
app = ShiftedFlows.bind(key, hooks)
File.foreach("expected.jsonl") do |line|
  text, code, body, calls = JSON.parse(line)
  trace.clear
  reply = app.call({"HTTP_X_STAMP"=>text})
  abort "scan #{text}" unless reply == [code, {}, [body]] && trace == calls
end
trace.clear
env = {"HTTP_X_STAMP"=>"123"}
abort "partial" unless ShiftedFlows.bind(key, hooks.except(scan)).call(env).first == 501 && trace.empty?
[nil, ->(_) { nil }, ->(_) { ["", 0] }, ->(_) { [7, true] }].each do |bad|
  abort "lookup" unless ShiftedFlows.bind(key, hooks.merge(read=>->(*) { bad })).call(env).first == 501
end
[nil, ["0", -1], [nil, 0], ["", 1], ["1", 0.5], ["", 0, 1]].each do |bad|
  abort "digits" unless ShiftedFlows.bind(key, hooks.merge(scan=>->(*) { bad })).call(env).first == 501
end
`
