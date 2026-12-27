package flows_test

import (
	"strings"
	"testing"
)

const reviewedWrappers = `package main
import (
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "os"
)
type desk struct{}
func (d *desk) allow(next http.HandlerFunc) http.HandlerFunc {
 return func(w http.ResponseWriter,r *http.Request) {
  need:="read"
  if r.Method=="POST"{need="edit"}
  if r.Header.Get("X-Role")!=need{w.WriteHeader(403);return}
  next(w,r)
 }
}
func (d *desk) other(next http.HandlerFunc) http.HandlerFunc {
 return func(w http.ResponseWriter,r *http.Request) {w.WriteHeader(401)}
}
func (d *desk) show(w http.ResponseWriter,r *http.Request){
 if r.Method=="POST"{w.WriteHeader(202);return}
 w.WriteHeader(204)
}
func main(){
 m:=http.NewServeMux()
 a,b:=&desk{},&desk{}
 m.HandleFunc("GET /item",a.allow(a.show))
 m.HandleFunc("POST /item",a.allow(a.show))
 m.HandleFunc("PATCH /item",b.allow(b.show))
 m.HandleFunc("DELETE /item",a.other(a.show))
 m.HandleFunc("PUT /item",a.allow(b.show))
 for _,method:=range []string{"GET","POST","DELETE"}{
  for _,role:=range []string{"read","edit",""}{
   r:=httptest.NewRequest(method,"/item",nil)
   r.Header.Set("X-Role",role)
   w:=httptest.NewRecorder()
   m.ServeHTTP(w,r)
   json.NewEncoder(os.Stdout).Encode([]any{method,role,w.Code})
  }
 }
}
`

func TestWrapperPoliciesAreBoundPerRoute(t *testing.T) {
	r, replies := scan(t, reviewedWrappers)
	if len(r.Flows) != 5 || len(r.Issues) != 0 {
		t.Fatal(r)
	}
	get, post := r.Flows[0].Hooks[0].Guard, r.Flows[1].Hooks[0].Guard
	patch, del, put := r.Flows[2].Hooks[0].Guard, r.Flows[3].Hooks[0].Guard, r.Flows[4].Hooks[0].Guard
	if get == nil || post == nil || patch == nil || del == nil || put != nil ||
		*get != *post || get.Receiver == "" || get.Receiver == patch.Receiver || get.Declaration == del.Declaration || get.Declaration != patch.Declaration {
		t.Fatal(get, post, patch, del, put)
	}
	compare(t, r, replies, reviewedWrappers, checkPolicies)
}

func TestWrappersStayLocalWhenTheReceiverMayChange(t *testing.T) {
	for _, change := range []string{"a=b", "_=&a"} {
		src := strings.Replace(reviewedWrappers, "a,b:=&desk{},&desk{}", "a,b:=&desk{},&desk{};"+change, 1)
		r, _ := scan(t, src)
		if len(r.Flows) != 5 || r.Flows[0].Wrapper == "" || r.Flows[0].Hooks[0].Guard != nil || r.Flows[2].Hooks[0].Guard == nil {
			t.Fatal(change, r)
		}
	}
}

func TestFunctionWrapperUsesOnlyItsDeclaration(t *testing.T) {
	r, _ := scan(t, sample)
	if len(r.Flows) != 2 || r.Flows[0].Hooks[0].Guard == nil || r.Flows[1].Hooks[0].Guard == nil ||
		r.Flows[0].Hooks[0].Guard.Receiver != "" || *r.Flows[0].Hooks[0].Guard != *r.Flows[1].Hooks[0].Guard {
		t.Fatal(r)
	}
}

const checkPolicies = `
require_relative "flows/flows"
plans = JSON.parse(File.read("report.json")).fetch("flows").to_h { |p| [p.fetch("binding").first, p] }
group = ->(method) { plans.fetch(method).fetch("hooks").first.fetch("guard").values_at("declaration","receiver") }
bindings = plans.transform_values { |p| p.fetch("binding") }
events = []
guard = lambda do |binding, policy, env, state, inner|
  abort "binding" unless binding.frozen? && binding == bindings.fetch(env.fetch("REQUEST_METHOD"))
  abort "shared state" unless state.empty?
  state[:role] = policy
  events << [binding.first,policy]
  next [403,{},[]] unless policy == env["HTTP_X_ROLE"]
  inner.call
end
other = lambda do |binding, policy, env, state, inner|
  events << [binding.first,policy]
  [401,{},[]]
end
rules = {bindings["GET"]=>"read",bindings["POST"]=>"edit",bindings["PATCH"]=>"read",bindings["PUT"]=>"read"}
wrappers = {
  group.call("GET") => {call:guard,policies:rules},
  group.call("DELETE") => {call:other,policies:{bindings["DELETE"]=>"never"}}
}
apps = bindings.transform_values { |binding| ShiftedFlows.bind(binding, {}, {}, wrappers) }
env = {"REQUEST_METHOD"=>"GET","HTTP_X_ROLE"=>"read"}
# The mutable hash supplied at setup cannot redirect an existing binding.
rules[bindings["GET"]] = "edit"
rules[bindings["POST"]] = "read"
File.foreach("expected.jsonl") do |line|
  method, role, expected = JSON.parse(line)
  events.clear
  status = apps.fetch(method).call({"REQUEST_METHOD"=>method,"HTTP_X_ROLE"=>role}).first
  abort "policy or response" unless status==expected && events==[[method,{"GET"=>"read","POST"=>"edit","DELETE"=>"never"}.fetch(method)]]
end
events.clear
["PATCH","PUT"].each do |verb|
  abort "other receiver" unless apps.fetch(verb).call(env.merge("REQUEST_METHOD"=>verb)).first==501
end
binding = bindings.fetch("GET")
[{}, nil, Hash.new("read"), {binding=>nil}, {bindings.fetch("POST")=>"read"}].each do |missing|
  config = {group.call("GET") => {call:guard,policies:missing}}
  abort "missing policy" unless ShiftedFlows.bind(binding,{}, {},config).call(env).first==501
end
[{},nil,{call:false,policies:rules},{policies:rules}].each do |invalid|
  config = {group.call("GET") => invalid}
  abort "missing implementation" unless ShiftedFlows.bind(binding,{},{},config).call(env).first==501
end
key=plans.fetch("GET").fetch("wrapper")
abort "local nil" unless ShiftedFlows.bind(binding,{key=>nil},{},wrappers).call(env).first==501
local = ->(env,state,inner) { [429,{},[]] }
abort "local denied" unless ShiftedFlows.bind(binding,{key=>local},{},wrappers).call(env).first==429
abort "ran a fallback" unless events.empty?
`
