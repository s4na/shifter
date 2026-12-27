package flows_test

import (
	"strings"
	"testing"
)

const acquireSource = `package main
import(
 "context"
 "encoding/json"
 "fmt"
 "net/http"
 "net/http/httptest"
 "os"
)
var jobs=make(chan struct{},1)
var events []string
func mark(label string){events=append(events,fmt.Sprintf("%s=%d",label,len(jobs)))}
func printLabel(w http.ResponseWriter,r *http.Request){
 begin:="begin"
 defer mark(begin)
 select {
 case jobs <- struct{}{}:
    defer func(){<-jobs}()
 case <-r.Context().Done():
    return
 }
 end:="end"
 defer mark(end)
 if r.Method=="DELETE" { w.WriteHeader(202);return }
 mark("print")
 w.WriteHeader(204)
}
func main(){
 m:=http.NewServeMux()
 m.HandleFunc("POST /label",printLabel)
 m.HandleFunc("DELETE /label",printLabel)
 for _,method:=range []string{"POST","DELETE"} {
   for _,stopped:=range []bool{true,false}{
      events=nil
      ctx,stop:=context.WithCancel(context.Background())
      if stopped {
         jobs<-struct{}{}
         stop()
      }
      w:=httptest.NewRecorder()
      r:=httptest.NewRequest(method,"/label",nil).WithContext(ctx)
      m.ServeHTTP(w,r)
      mark("exit")
      stop()
      if stopped { <-jobs }
      json.NewEncoder(os.Stdout).Encode([]any{method,stopped,w.Code,events})
   }
 }
}
`

func TestSelectRegistersOnlyAnAcquiredResource(t *testing.T) {
	report, replies := scan(t, acquireSource)
	if len(report.Flows) != 2 || len(report.Issues) != 0 {
		t.Fatal(report)
	}
	for _, f := range report.Flows {
		if len(f.Hooks) != 7 || len(f.Replies) != 2 || f.Hooks[2].Kind != "acquire" || f.Hooks[3].Kind != "finish" ||
			len(f.Steps[2].Then) != 1 || f.Steps[2].Then[0].Key != f.Hooks[3].Key {
			t.Fatal(f)
		}
	}
	compare(t, report, replies, acquireSource, acquireRunner)
}

func TestSelectRequiresBothCasesAndTheSameResource(t *testing.T) {
	reversed := strings.Replace(acquireSource, `case jobs <- struct{}{}:
    defer func(){<-jobs}()
 case <-r.Context().Done():
    return`, `case <-r.Context().Done(): return
 case jobs <- struct{}{}: defer func(){<-jobs}()`, 1)
	if report, _ := scan(t, reversed); len(report.Flows) != 2 || reversed == acquireSource {
		t.Fatal(report)
	}
	for _, change := range [][2]string{
		{"select {", "select {default: return"},
		{"select {", "jobs=other; select {"},
		{"select {", "remember(&jobs); select {"},
		{"select {", "r=other; select {"},
		{"select {", "*r=*other; select {"},
		{"<-r.Context()", "<-other.Context()"},
		{"<-r.Context().Done()", "<-timer"},
		{"<-r.Context().Done()", "value:=<-r.Context().Done()"},
		{"return\n }", "mark(begin);return\n }"},
		{"return\n }", "mark(begin)\n }"},
		{"jobs <- struct{}{}", "jobs <- next()"},
		{"defer func()", "mark(begin);defer func()"},
		{"defer func(){<-jobs}()", "defer release(begin)"},
		{"defer func(){<-jobs}()", "defer func(j chan struct{}){<-j}(jobs)"},
		{"func(){<-jobs}", "func(){<-other}"},
		{"func(){<-jobs}", "func(){<-jobs; mark(begin)}"},
		{"func(){<-jobs}", "func(){<-queue()}"},
	} {
		src := strings.Replace(acquireSource, change[0], change[1], 1)
		if report, _ := scan(t, src); len(report.Flows) != 0 || len(report.Issues) != 2 {
			t.Fatal(change, report)
		}
	}
}

const acquireRunner = `
require_relative "flows/flows"
plans=JSON.parse(File.read("report.json")).fetch("flows")
File.foreach("expected.jsonl") do |line|
  method,stopped,code,events=JSON.parse(line)
  plan=plans.find{|p| p["binding"].first==method}
  binding=plan.fetch("binding")
  start,before,acquire,cancel,finish,after,send=plan.fetch("hooks").map{|h| h.fetch("key")}
  trace=[]
  active=stopped ? 1 : 0
  mark=->(name){trace << "#{name}=#{active}"}
  hooks={
    start=>->(_,state){state[:begin]="begin"},
    before=>->(_,state){-> {mark.call(state.fetch(:begin))}},
    acquire=>->(*) {
      next :cancelled if stopped
      active+=1
      -> {active-=1}
    },
    cancel=>->(*){[200,{},[]]},
    finish=>->(_,state){state[:end]="end"},
    after=>->(_,state){-> {mark.call(state.fetch(:end))}},
    send=>->(*) { mark.call("print") }
  }
  env={"REQUEST_METHOD"=>method}
  run=->(bindings){ShiftedFlows.bind(binding,bindings).call(env).first}
  actual=run.call(hooks)
  mark.call("exit")
  abort "order #{actual} #{trace} #{events}" unless actual==code && trace==events
  trace.clear
  [cancel,acquire].each do |missing|
    abort "preflight" unless run.call(hooks.except(missing))==501 && trace.empty?
  end
  next if stopped || method=="DELETE"
  abort "invalid acquisition" unless run.call(hooks.merge(acquire=>->(*){true}))==501 && trace==["begin=0"]
  trace.clear
  begin
    run.call(hooks.merge(send=>->(*){raise "stop"}))
    abort "swallowed exception"
  rescue RuntimeError => e
    abort "cleanup on exception" unless e.message=="stop" && active==0 && trace==["end=1","begin=0"]
  end
end
`
