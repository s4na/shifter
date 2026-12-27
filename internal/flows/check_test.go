package flows_test

import (
	"strings"
	"testing"
)

const early = `package main
import (
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "os"
 "strings"
)
type actor struct{ role string }
func outer(next func(http.ResponseWriter,*http.Request,actor)) http.HandlerFunc{
 return func(w http.ResponseWriter,r *http.Request) {
  role:=r.Header.Get("X-Role")
  if role==""{w.WriteHeader(401);return}
  next(w,r,actor{role})
 }
}
func inspect(w http.ResponseWriter,r *http.Request) bool {
 if r.Header.Get("X-Ready")=="yes"{return true}
 w.WriteHeader(409)
 return false
}
func allowed(w http.ResponseWriter, a actor) bool {
 if a.role=="editor" {return true}
 w.WriteHeader(403)
 return false
}
func save(w http.ResponseWriter,r *http.Request,a actor){
 if !inspect(w,r){return}
 if !allowed(w,a){return}
 if r.Method=="POST"{http.Redirect(w,r,"/done",303);return}
 if r.Method=="PATCH"{w.WriteHeader(204);return}
 w.Write([]byte("complete"))
}
func main(){
 m:=http.NewServeMux()
 m.HandleFunc("POST /save",outer(save))
 m.HandleFunc("PATCH /save",outer(save))
 m.HandleFunc("GET /save",outer(save))
 for _,method:=range []string{"POST","PATCH","GET","HEAD"}{
  for _,role:=range []string{"","editor","reader"}{
   for _,ready:=range []string{"","yes"}{
    r:=httptest.NewRequest(method,"/save",nil)
    r.Header.Set("X-Role",role)
    r.Header.Set("X-Ready",ready)
    w:=httptest.NewRecorder()
    m.ServeHTTP(w,r)
    headers:=map[string]string{}
    for k,v:=range w.Result().Header{headers[strings.ToLower(k)]=v[0]}
    body:=w.Body.String()
    if method=="HEAD"{body=""}
    json.NewEncoder(os.Stdout).Encode([]any{method,role,ready,w.Code,headers,body})
   }
  }
 }
}
`

func TestEarlyReturnMatchesAuthorizedAndDeniedRequests(t *testing.T) {
	r, replies := scan(t, early)
	if len(r.Flows) != 3 || len(r.Issues) != 0 {
		t.Fatal(r)
	}
	for _, f := range r.Flows {
		if len(f.Hooks) != 5 || f.Wrapper == "" || len(f.Replies) != 3 {
			t.Fatal(f)
		}
		for _, n := range []int{1, 3} {
			h := f.Hooks[n]
			if h.Kind != "predicate" || h.Check == nil || h.Check.Finish != f.Hooks[n+1].Key || h.Check.Declaration == "" || (h.Check.Parameter != "") != (n == 3) {
				t.Fatal(h)
			}
		}
	}
	compare(t, r, replies, early, checkReturn)
}

func TestOnlyDirectChecksCanSupplyTheWholeRefusal(t *testing.T) {
	for _, change := range []string{
		"if allowed(w,a){return}",
		"if !allowed(w,a){w.WriteHeader(400);return}",
		"if !allowed(w,a){return}else{w.WriteHeader(400)}",
		"if !allowed(w,a)&&other(){return}",
		"if k:=a;!allowed(w,k){return}",
		"b:=a;if !allowed(w,b){return}",
		"a=actor{};if !allowed(w,a){return}",
		"_=&a;if !allowed(w,a){return}",
		"if !allowed(other,a){return}",
	} {
		src := strings.Replace(early, "if !allowed(w,a){return}", change, 1)
		r, _ := scan(t, src)
		if len(r.Flows) != 3 {
			t.Fatal(change, r)
		}
		for _, f := range r.Flows {
			for _, h := range f.Hooks {
				if h.Check != nil && h.Check.Parameter != "" {
					t.Fatal(change, h)
				}
			}
		}
	}
}

const checkReturn = `
require_relative "flows/flows"
plans = JSON.parse(File.read("report.json")).fetch("flows")
events = []
hooks_for = lambda do |flow|
  binding = flow.fetch("binding")
  wrapper, first, _, second = flow.fetch("hooks").map { |h| h.fetch("key") }
  {
    wrapper => lambda do |env,state,inner|
      events << :outer
      next [401,{},[]] if env.fetch("role").empty?
      state[:actor] = env.fetch("role") unless env["omit"]
      inner.call
    end,
    first => ShiftedFlows.check(binding,first) do |route,env,state|
      events << :ready
      abort "route" unless route.frozen? && route == binding
      env["ready"] == "yes" ? true : [409,{},[]]
    end,
    second => ShiftedFlows.check(binding,second,argument: :actor) do |route,env,state,actor|
      events << :policy
      abort "actor" unless actor == state.fetch(:actor)
      actor == "editor" ? true : [403,{},[]]
    end
  }
end
apps=plans.to_h do |plan|
  binding=plan.fetch("binding")
  [binding.first,ShiftedFlows.bind(binding,hooks_for.call(plan))]
end
File.foreach("expected.jsonl") do |line|
  method,role,ready,status,headers,body=JSON.parse(line)
  events.clear
  app=apps.fetch(method=="HEAD" ? "GET" : method)
  code,fields,chunks=app.call({"REQUEST_METHOD"=>method,"role"=>role,"ready"=>ready})
  order=[:outer,:ready,:policy].take({401=>1,409=>2}.fetch(status,3))
  abort "response or order" unless [code,fields,chunks.join]==[status,headers,body] && events==order
end
flow=plans.first
binding=flow.fetch("binding")
hooks=hooks_for.call(flow)
outer,first,ret,second=flow.fetch("hooks").map{|h|h.fetch("key")}
env={"REQUEST_METHOD"=>binding.first,"role"=>"editor","ready"=>"yes"}
abort "missing callback" if ShiftedFlows.check(binding,first)
abort "required extra" if ShiftedFlows.check(binding,second){true}
abort "unexpected extra" if ShiftedFlows.check(binding,first,argument: :actor){true}
abort "not a check" if ShiftedFlows.check(binding,ret){true}
events.clear
[
 hooks.except(outer), hooks.except(first), hooks.except(second), hooks.merge(ret=>nil),
 hooks.merge(first=>hooks[second]), hooks.merge(second=>hooks_for.call(plans.last)[second])
].each do |invalid|
  abort "incomplete" unless ShiftedFlows.bind(binding,invalid).call(env).first==501 && events.empty?
end
abort "missing actor" unless apps.fetch(binding.first).call(env.merge("omit"=>true)).first==501 && events==[:outer,:ready]
[nil,false,1,{},[204,{},[]],[403,nil,[]],[403,{},nil],[600,{},[]]].each do |value|
  events.clear
  broken=hooks.merge(first=>ShiftedFlows.check(binding,first){value})
  abort "invalid decision" unless ShiftedFlows.bind(binding,broken).call(env).first==501 && events==[:outer]
end
# Individual hooks remain valid for custom response handling.
events.clear
manual=hooks.merge(first=>->(*){true}, ret=>->(*){[429,{},[]]})
abort "manual refusal" unless ShiftedFlows.bind(binding,manual).call(env).first==429 && events==[:outer]
`
