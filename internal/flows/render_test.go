package flows_test

import (
	"strings"
	"testing"
)

const display = `package main
import(
 "encoding/json"
 "fmt"
 "net/http"
 "net/http/httptest"
 "os"
)
type site struct{}
type page struct{label string}
var other site
func (s *site) gate(next func(http.ResponseWriter,*http.Request,page)) http.HandlerFunc{
 return func(w http.ResponseWriter,r *http.Request){
  label:=r.Header.Get("X-Actor")
  if label==""{w.WriteHeader(401);return}
  next(w,r,page{label})
 }
}
func (s *site) card(w http.ResponseWriter,r *http.Request,name string,code int,data page){
 w.Header().Set("X-Layout","card")
 w.WriteHeader(code)
 fmt.Fprint(w,name+":"+data.label)
}
func (s *site) banner(w http.ResponseWriter,r *http.Request,name string,code int,data page){
 w.Header().Set("X-Layout","banner")
 w.WriteHeader(code)
 fmt.Fprint(w,name+":"+data.label)
}
func (s *site) show(w http.ResponseWriter,r *http.Request,actor page){
 if r.Method=="POST"{s.card(w,r,"saved",202,page{actor.label});return}
 if r.Method=="HEAD"{s.banner(w,r,"small",200,actor);return}
 s.card(w,r,"#{raise 'not code'}",200,actor)
}
func main(){
 m:=http.NewServeMux()
 s:=&site{}
 m.HandleFunc("GET /tiles",s.gate(s.show))
 m.HandleFunc("POST /tiles",s.gate(s.show))
 for _,method:=range []string{"GET","HEAD","POST"}{
  for _,actor:=range []string{"","blue","green"}{
   r:=httptest.NewRequest(method,"/tiles",nil)
   r.Header.Set("X-Actor",actor)
   w:=httptest.NewRecorder()
   m.ServeHTTP(w,r)
   body:=w.Body.String()
   if method=="HEAD"{body=""}
   json.NewEncoder(os.Stdout).Encode([]any{method,actor,w.Code,w.Header().Get("X-Layout"),body})
  }
 }
}
`

func TestRenderKeepsTheBindingDeclarationAndCallSite(t *testing.T) {
	r, replies := scan(t, display)
	if len(r.Flows) != 2 || len(r.Issues) != 0 {
		t.Fatal(r)
	}
	for _, flow := range r.Flows {
		if flow.Wrapper == "" || len(flow.Hooks) != 4 {
			t.Fatal(flow)
		}
		for _, h := range flow.Hooks[1:] {
			if h.Kind != "finish" || h.Render == nil || h.Render.Data == "" || h.Render.Data == h.Render.DataEnd || h.Render.Declaration == "" {
				t.Fatal(h)
			}
		}
		post, head, get := flow.Hooks[1].Render, flow.Hooks[2].Render, flow.Hooks[3].Render
		if post.Declaration == head.Declaration || post.Declaration != get.Declaration || post.Name != "saved" || post.Status != 202 || get.Status != 200 {
			t.Fatal(post, head, get)
		}
	}
	compare(t, r, replies, display, renderBindings)
}

func TestRenderRequiresOneStaticCallToTheSameReceiver(t *testing.T) {
	const call = `s.card(w,r,"saved",202,page{actor.label})`
	for _, replacement := range []string{
		`other.card(w,r,"saved",202,actor)`,
		`s.card(w,r,actor.label,202,actor)`,
		`s.card(w,r,"saved",code,actor)`,
		`s.card(w,r,"saved",99,actor)`,
		`s.card(w,r,"saved",610,actor)`,
		`s.card(w,r,"",202,actor)`,
		`s.card(w,r,"\xff",202,actor)`,
		`s.card(w,r,"saved",202,build(actor))`,
		`s.card(w,r,"saved",202,site{})`,
		`s.card(w,copy,"saved",202,actor)`,
		`s.card(alt,r,"saved",202,actor)`,
		`logAccess();` + call,
		call + `;cleanup()`,
	} {
		report, _ := scan(t, strings.Replace(display, call, replacement, 1))
		if len(report.Flows) != 2 {
			t.Fatal(replacement, report)
		}
		for _, f := range report.Flows {
			if len(f.Hooks) != 4 || f.Hooks[1].Render != nil || f.Hooks[2].Render == nil {
				t.Fatal(replacement, f)
			}
		}
	}
}

func TestRenderCarriesFixedArgumentsThroughAManualCondition(t *testing.T) {
	src := `package web
import "net/http"
type view struct{}
func show(w http.ResponseWriter,r *http.Request, name string, status int, values view){}
func install(m *http.ServeMux,active func()bool){
 m.HandleFunc("GET /card",func(w http.ResponseWriter,r *http.Request){
  if !active(){return}
  show(w,r,"new"+"s",201+1,view{})
 })
}`
	report, _ := scan(t, src)
	if len(report.Flows) != 1 || len(report.Flows[0].Hooks) != 3 {
		t.Fatal(report)
	}
	entry := report.Flows[0].Hooks[2].Render
	if entry == nil || entry.Name != "news" || entry.Status != 202 {
		t.Fatal(entry)
	}
	for _, change := range []string{
		strings.Replace(src, "name string", "name Label", 1),
		strings.Replace(src, "status int", "status Code", 1),
		strings.Replace(src, "values view", "values any", 1),
		strings.Replace(src, "if !active()", "r=copy; if !active()", 1),
		strings.Replace(src, "values view){}", "values view)error{return nil}", 1),
	} {
		report, _ := scan(t, change)
		if len(report.Flows) > 0 || len(report.Issues) != 1 {
			t.Fatal(report)
		}
	}
}

const renderBindings = `
require_relative "flows/flows"
plans=JSON.parse(File.read("report.json")).fetch("flows")
events=[]
layout=lambda do |kind|
 lambda do |route,env,state,name,status,data|
   abort "binding" unless route.frozen? && route==env.fetch("binding")
   abort "name" unless name.frozen?
   events << :render
   body=env["REQUEST_METHOD"]=="HEAD" ? [] : [name+":"+data]
   [status,{"x-layout"=>kind},body]
 end
end
hooks_for=lambda do |plan|
 binding=plan.fetch("binding")
 outer,post,head,get=plan.fetch("hooks")
 renderers={
  post.fetch("render").fetch("declaration")=>layout.call("card"),
  head.fetch("render").fetch("declaration")=>layout.call("banner")
 }
 hooks={outer.fetch("key")=>lambda do |env,state,inner|
  events << :guard
  next [401,{},[]] if env["role"].empty?
  state[:actor]=env["role"]
  inner.call
 end}
 [post,head,get].each do |entry|
  key=entry.fetch("key")
  hooks[key]=ShiftedFlows.render(binding,key,renderers) do |route,env,state|
   abort "data binding" unless route==binding
   events << :data
   state.fetch(:actor) unless env["missing"]
  end
 end
 hooks
end
File.foreach("expected.jsonl") do |line|
 method,role,code,layout_name,body=JSON.parse(line)
 binding_method=method=="HEAD" ? "GET" : method
 plan=plans.find{|p|p["binding"].first==binding_method}
 binding=plan["binding"]
 app=ShiftedFlows.bind(binding,hooks_for.call(plan))
 events.clear
 status,headers,chunks=app.call({"REQUEST_METHOD"=>method,"binding"=>binding,"role"=>role})
 abort "response" unless [status,headers.fetch("x-layout",""),chunks.join]==[code,layout_name,body]
 abort "order" unless events==(role.empty? ? [:guard] : [:guard,:data,:render])
end
plan=plans.first
binding=plan.fetch("binding")
outer,post,head,get=plan.fetch("hooks").map{|h|h.fetch("key")}
hooks=hooks_for.call(plan)
env={"role"=>"blue","binding"=>binding,"REQUEST_METHOD"=>binding.first}
unlisted=Hash.new(layout.call("wrong"))
abort "missing renderer" if ShiftedFlows.render(binding,get,unlisted){1}
decl=plan.fetch("hooks").last.fetch("render").fetch("declaration")
registered={decl=>layout.call("card")}
abort "non-render hook" if ShiftedFlows.render(binding,outer,registered){1}
abort "missing data" if ShiftedFlows.render(binding,get,registered)
abort "invalid renderer" if ShiftedFlows.render(binding,get,{decl=>1}){1}
abort "unknown route" if ShiftedFlows.render(["GET","/else","noop"],get,registered){1}
events.clear
[
 hooks.except(outer),hooks.except(head),hooks.merge(post=>nil),
 hooks.merge(post=>hooks[get]),hooks.merge(head=>hooks[post]),
 hooks.merge(get=>hooks_for.call(plans.last)[get])
].each do |incomplete|
 abort "wrong binding" unless ShiftedFlows.bind(binding,incomplete).call(env).first==501 && events.empty?
end
abort "missing value" unless ShiftedFlows.bind(binding,hooks).call(env.merge("missing"=>true)).first==501 && events==[:guard,:data]
`
