package flows_test

import (
	"strings"
	"testing"
)

const wrappedResults = `package main
import (
 "encoding/json"
 "fmt"
 "net/http"
 "net/http/httptest"
 "os"
)

var trace string
type fault struct { status int; label string }
func(f fault) Error() string { return f.label }
type stream struct { input string; i int }
type meter struct{}
func(meter) Query(s string)(*stream,error){
 trace+="q"
 if s=="lost"{return nil,fault{503,"away"}}
 return &stream{s,0},nil
}
func(s *stream) Next() bool{trace+="?"; s.i++; return s.i<=len(s.input)}
func(s *stream) Close(){trace+="c"}
func(s *stream) Bad()bool{trace+="r";return s.input[s.i-1]=='x'}
func total(n int)(int,error){ trace+="t";return n,nil }
type job func(http.ResponseWriter,*http.Request,string)(any,error)
func attach(fn job, strict bool)http.HandlerFunc{
 return func(w http.ResponseWriter,r *http.Request){
  trace+="a"
  input:=r.Header.Get("X-Input")
  if strict && input==""{w.WriteHeader(401);return}
  result,err:=fn(w,r,input)
  trace+="z"
  if err!=nil{w.WriteHeader(err.(fault).status);fmt.Fprint(w,err.Error());return}
  fmt.Fprint(w,result)
 }
}
func measure(_ http.ResponseWriter,r *http.Request,s string)(any,error){
 rows,err:=meter{}.Query(s)
 if err!=nil{return nil,err}
 defer rows.Close()
 n:=0
 for rows.Next(){
  if rows.Bad(){return nil,fault{422,"invalid"}}
  n++
 }
 return total(n)
}
func main(){
 mux:=http.NewServeMux()
 mux.HandleFunc("GET /full",attach(measure,true))
 mux.HandleFunc("GET /basic",attach(measure,false))
 for _,path:=range []string{"/full","/basic"}{
  for _,arg:=range []string{"","x","abc","bxz","lost","5"}{
   r:=httptest.NewRequest("GET",path,nil)
   r.Header.Set("X-Input",arg);trace=""
   w:=httptest.NewRecorder();mux.ServeHTTP(w,r)
   json.NewEncoder(os.Stdout).Encode([]any{path,arg,w.Code,w.Body.String(),trace})
  }
 }
}
`

func TestWrappedResults(t *testing.T) {
	report, replies := scan(t, wrappedResults)
	if len(report.Flows) != 2 || len(report.Issues) != 0 {
		t.Fatal(report)
	}
	for _, f := range report.Flows {
		if f.ResultOption == nil || *f.ResultOption != (f.Binding[1] == "/full") || f.Wrapper == "" || f.Hooks[0].Guard != nil {
			t.Fatal(f)
		}
		if len(f.Steps) < 4 || f.Steps[0].Then[0].Op != "forward" || f.Steps[3].Op != "cursor" || f.Steps[3].Then[0].Then[0].Op != "failure" {
			t.Fatal(f.Steps)
		}
	}
	compare(t, report, replies, wrappedResults, resultCheck)
}

func TestResultRequiresKnownWrapperShape(t *testing.T) {
	for _, change := range [][2]string{
		{"strict bool", "strict any"},
		{"(any,error){\n rows", "(any,int){\n rows"},
		{"(any,error){\n rows", "(any,error){\n return\n rows"},
		{"return total(n)", "return unknown(n)"},
		{"return total(n)", "return n"},
		{"return total(n)", "n++"},
		{"attach(measure,", "attach(missing,"},
		{"type job func(http.ResponseWriter,*http.Request,string)(any,error)", "type job any"},
	} {
		s := strings.ReplaceAll(wrappedResults, change[0], change[1])
		r, _ := scan(t, s)
		if s == wrappedResults || len(r.Flows) != 0 || len(r.Issues) != 2 {
			t.Fatal(change, r)
		}
	}
	s := strings.Replace(wrappedResults, "attach(measure,true)", "attach(measure,unknownOption)", 1)
	r, _ := scan(t, s)
	if len(r.Flows) != 1 || len(r.Issues) != 1 {
		t.Fatal(r)
	}
}

const resultCheck = `
require_relative "flows/flows"
plans = JSON.parse(File.read("report.json")).fetch("flows")
events = +""
apps = plans.to_h do |plan|
  binding = plan.fetch("binding")
  by_kind = plan.fetch("hooks").group_by { |h| h.fetch("kind") }.transform_values { |list| list.map { |h| h.fetch("key") } }
  hooks = {
    by_kind["around"].first => lambda do |env,s,inner,strict|
      events << "a"
      s[:input] = env.fetch("HTTP_X_INPUT")
      next [401,{},[]] if strict && s[:input].empty?
      pair = inner.call
      events << "z"
      if pair.error
        abort "wrong type" unless pair.error.type=="fault"
        [pair.error.fields.fetch("status"),{},[pair.error.fields.fetch("label")]]
      else
        [200,{},[pair.value.to_s]]
      end
    end,
    by_kind["nil"].first => lambda do |env,s|
      events << "q"
      failure = ShiftedFlows::Failure.new("fault",{"status"=>503,"label"=>"away"}) if s[:input]=="lost"
      {"err"=>failure}
    end,
    by_kind["defer"].first => ->(env,s) { -> { events << "c" } },
    by_kind["run"].first => ->(env,s) { s[:n]=0 },
    by_kind["cursor"].first => ->(env,s) { events << "?"; s[:n]<s[:input].bytesize },
    by_kind["predicate"].first => ->(env,s) { events << "r"; s[:input][s[:n]]=="x" },
    by_kind["run"].last => ->(env,s) { s[:n]+=1 },
    by_kind["result"].first => ->(env,s) { events << "t"; ShiftedFlows::Result.new(s[:n],nil) }
  }
  env = {"HTTP_X_INPUT"=>"a"}
  hooks.each_key do |key|
    events.clear
    status = ShiftedFlows.bind(binding,hooks.except(key)).call(env).first
    abort "missing hook" unless status==501 && events.empty?
  end
  ["cursor","result"].each do |kind|
    events.clear
    bad = hooks.merge(by_kind[kind].first=>->(env,s) { [200,{},[]] })
    status = ShiftedFlows.bind(binding,bad).call(env).first
    abort "invalid value" unless status==501 && events.end_with?("c")
  end
  ["cursor","predicate"].each do |kind|
    events.clear
    bad = hooks.merge(by_kind[kind].first=>->(env,s) { [].each.next })
    begin
      ShiftedFlows.bind(binding,bad).call(env)
      abort "swallowed iteration failure"
    rescue StopIteration
      abort "cleanup or terminal order" unless events.end_with?("c") && !events.include?("t") && !events.include?("z")
    end
  end
  [binding[1],ShiftedFlows.bind(binding,hooks)]
end
File.foreach("expected.jsonl") do |line|
  path,input,status,body,trace = JSON.parse(line)
  events.clear
  actual,_,parts=apps.fetch(path).call({"HTTP_X_INPUT"=>input})
  abort "result or order" unless [actual,parts.join,events]==[status,body,trace]
end
`

func TestOnlyStaticErrorsCanBypassResultHooks(t *testing.T) {
	for _, value := range []string{`fault{422,s}`, `fault{status:422,label:"bad"}`, `&fault{422,"bad"}`, `fault{422,"\xff"}`} {
		src := strings.Replace(wrappedResults, `fault{422,"invalid"}`, value, 1)
		r, _ := scan(t, src)
		if len(r.Flows) != 2 || r.Flows[0].Steps[3].Then[0].Then[0].Op != "result" {
			t.Fatal(value, r)
		}
	}
	src := strings.Replace(wrappedResults, "return nil,err", "return nil,other()", 1)
	r, _ := scan(t, src)
	if len(r.Flows) != 2 || r.Flows[0].Steps[0].Then[0].Op != "result" {
		t.Fatal(r)
	}
}
