package flows_test

import (
	"strings"
	"testing"
)

const cleanupSource = `package main
import(
 "net/http"
 "net/http/httptest"
 "os"
 "encoding/json"
)
type token string
var events []string
func release(id string){events=append(events,id)}
func (t token) Done(){release(string(t))}
func wrap(next http.HandlerFunc)http.HandlerFunc{
 return func(w http.ResponseWriter,r *http.Request){
   release("open")
   next(w,r)
   release("close")
 }
}
func queue(w http.ResponseWriter,r *http.Request){
 mark:=token("initial")
 defer mark.Done()
 mark=token("changed")
 for _,id:=range []string{"first","second"}{
   defer release(id)
   if r.Method=="DELETE"{
     w.WriteHeader(202)
     return
   }
 }
 release("sent")
 w.WriteHeader(204)
}
func main(){
 m:=http.NewServeMux()
 m.HandleFunc("POST /queue",wrap(queue))
 m.HandleFunc("DELETE /queue",wrap(queue))
 for _,method:=range []string{"POST","DELETE"}{
   events=nil
   w:=httptest.NewRecorder()
   m.ServeHTTP(w,httptest.NewRequest(method,"/queue",nil))
   json.NewEncoder(os.Stdout).Encode([]any{method,w.Code,events})
 }
}
`

func TestCleanupRunsAtHandlerExit(t *testing.T) {
	report, replies := scan(t, cleanupSource)
	if len(report.Flows) != 2 || len(report.Issues) != 0 {
		t.Fatal(report)
	}
	for _, f := range report.Flows {
		if len(f.Hooks) != 7 || f.Hooks[2].Kind != "defer" || f.Hooks[4].Kind != "defer" {
			t.Fatal(f)
		}
	}
	compare(t, report, replies, cleanupSource, cleanupRunner)
}

func TestOnlyBoundLocalValuesCanBeDeferred(t *testing.T) {
	for _, replace := range []string{
		"defer release(w)",
		"defer release(r)",
		"store(func(){});defer release(id)",
		"defer release(id, mark)",
		"defer release(read())",
		"defer w.Flush()",
		"defer func(){release(id)}()",
		"defer other(id)",
	} {
		report, _ := scan(t, strings.Replace(cleanupSource, "defer release(id)", replace, 1))
		if len(report.Flows) != 0 || len(report.Issues) != 2 {
			t.Fatal(replace, report)
		}
	}
}

const cleanupRunner = `
require_relative "flows/flows"
plans=JSON.parse(File.read("report.json")).fetch("flows")
File.foreach("expected.jsonl") do |line|
  method,code,expected=JSON.parse(line)
  plan=plans.find{|p|p["binding"].first==method}
  key=plan.fetch("binding")
  loop_key=plan.fetch("steps").find{|s|s["op"]=="range"}.fetch("key")
  wrapper,create,first,change,next_job,early,send=plan.fetch("hooks").map{|h|h.fetch("key")}
  trace=[]
  hooks={
    wrapper=>->(_,state,inner){trace<<"open"; result=inner.call;trace<<"close";result},
    create=>->(_,state){state[:job]="initial"},
    first=>->(_,state){token=state.fetch(:job); -> {trace<<token}},
    change=>->(_,state){state[:job]="changed"},
    next_job=>->(_,state){id=ShiftedFlows.item(state,loop_key).last; -> {trace<<id}},
    early=>->(*){[202,{},[]]},
    send=>->(*){trace<<"sent";[204,{},[]]}
  }
  env={"REQUEST_METHOD"=>method}
  app=ShiftedFlows.bind(key,hooks)
  status = app.call(env).first
  abort "incorrect order #{status} #{trace} #{expected} " unless status==code && trace==expected
  trace.clear
  abort "preflight" unless ShiftedFlows.bind(key,hooks.except(next_job)).call(env).first==501 && trace.empty?
  bad=hooks.merge(next_job=>->(*){nil})
  abort "partial cleanup" unless ShiftedFlows.bind(key,bad).call(env).first==501 && trace==["open","initial","close"]
  next unless method=="POST"
  trace.clear
  explode=hooks.merge(next_job=>->(_,s){id=ShiftedFlows.item(s,loop_key).last; -> {trace<<id; raise "failure" if id=="second"} })
  begin
    ShiftedFlows.bind(key,explode).call(env)
    abort "swallowed error"
  rescue RuntimeError => e
    abort "lost cleanup" unless e.message=="failure" && trace==["open","sent","second","first","initial"]
  end
  trace.clear
  begin
    ShiftedFlows.bind(key,hooks.merge(send=>->(*){raise "stop"})).call(env)
    abort "swallowed error"
  rescue RuntimeError => e
    abort "lost cleanup" unless e.message=="stop" && trace==["open","second","first","initial"]
  end
end
`
