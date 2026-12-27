package flows_test

import (
	"strings"
	"testing"
)

const palette = `package main
import(
 "net/http"
 "net/http/httptest"
 "os"
 "encoding/json"
)
type swatch struct{ Code string; Rank int64 }
func gate(next http.HandlerFunc)http.HandlerFunc{
 return func(w http.ResponseWriter,r *http.Request){
  if r.Header.Get("X-Test")==""{w.WriteHeader(403);return}
  next(w,r)
 }
}
func show(w http.ResponseWriter,r *http.Request){
 palette:=[]swatch{{"leaf",1},{"sky",2},{"sand",3},{"sky",4}}
 chosen:=[]swatch{}
 if r.Method=="POST" {chosen=[]swatch{{"sky",8},{"sky",4},{"rose",9}}}
 byCode:=map[string]bool{"sand":false}
 byRank:=map[int64]bool{}
 out:=[]swatch{{"base",0}}
 for _,s:=range chosen{byCode[s.Code]=true}
 for _,s:=range chosen{byRank[s.Rank]=true}
 for _,s:=range palette{if byCode[s.Code]{out=append(out,s)}}
 for _,s:=range palette{if !byRank[s.Rank]{out=append(out,s)}}
 json.NewEncoder(w).Encode(out)
}
func main(){
 m:=http.NewServeMux()
 m.HandleFunc("GET /palette",gate(show))
 m.HandleFunc("POST /palette",gate(show))
 for _,method:=range []string{"GET","POST"}{
  for _,access:=range []string{"","ok"}{
   r:=httptest.NewRequest(method,"/palette",nil)
   r.Header.Set("X-Test",access)
   w:=httptest.NewRecorder()
   m.ServeHTTP(w,r)
   json.NewEncoder(os.Stdout).Encode([]any{method,access,w.Code,w.Body.String()})
  }
 }
}
`

func TestRowMembershipMatchesGo(t *testing.T) {
	report, replies := scan(t, palette)
	if len(report.Flows) != 2 || len(report.Issues) != 0 {
		t.Fatal(report)
	}
	for _, f := range report.Flows {
		var count int
		for _, step := range f.Steps {
			if step.Op != "rows" {
				continue
			}
			rows := step.Rows
			if rows == nil || rows.Exclude != (count == 3) || (rows.Output == "out") != (count >= 2) ||
				(rows.KeyType == "integer") != (count%2 == 1) {
				t.Fatal(step)
			}
			count++
		}
		if count != 4 {
			t.Fatal(f)
		}
	}
	compare(t, report, replies, palette, rowRunner)
}

func TestRowMembershipRequiresTheWholeLoop(t *testing.T) {
	for _, pair := range [][2]string{
		{"byCode[s.Code]=true", "byCode[s.Code]=false"},
		{"byCode[s.Code]=true}", "byCode[s.Code]=true; note(s)}"},
		{"if byCode[s.Code]", "if enabled() && byCode[s.Code]"},
		{"if byCode[s.Code]", "if ok:=record(s); byCode[s.Code]"},
		{"out=append(out,s)", "out=append(other,s)"},
		{"out=append(out,s)", "out=append(out,transform(s))"},
		{"out=append(out,s)", "out=append(out,s);note(s)"},
		{"out=append(out,s)", "palette=append(palette,s)"},
		{"map[int64]bool{}", "[]bool{}"},
		{"map[string]bool", "map[any]bool"},
		{"func show", "func append(a []swatch,b swatch)[]swatch{return nil};func show"},
	} {
		old, next := pair[0], pair[1]
		src := strings.Replace(palette, old, next, 1)
		report, _ := scan(t, src)
		if len(report.Flows) != 2 {
			t.Fatal(next, report)
		}
		var count int
		for _, step := range report.Flows[0].Steps {
			if step.Op == "rows" {
				count++
			}
		}
		if count >= 4 {
			t.Fatalf("unsafe collection rewrite for %q", next)
		}
	}
}

const rowRunner = `
require_relative "flows/flows"
plans=JSON.parse(File.read("report.json")).fetch("flows")
swatch=->(code,rank){{"Code"=>code,"Rank"=>rank}}
init=lambda do
  {
    "palette"=>[swatch.call("leaf",1),swatch.call("sky",2),swatch.call("sand",3),swatch.call("sky",4)],
    "chosen"=>[], "byCode"=>Hash.new(true).merge("sand"=>false),
    "byRank"=>{}, "out"=>[swatch.call("base",0)]
  }
end
plans.each do |plan|
  key=plan.fetch("binding")
  around,prepare,post,setup,*loops,finish=plan.fetch("hooks").map{|h|h.fetch("key")}
  abort "wrong rows" unless loops.size==4
  calls=0
  hooks={
    around=>lambda do |env,state,inner|
      calls+=1
      env.fetch("access").empty? ? [403,{},[]] : inner.call
    end,
    prepare=>->(_,s){s.merge!(init.call.slice("palette","chosen"))},
    post=>->(_,s){s["chosen"]=[swatch.call("sky",8),swatch.call("sky",4),swatch.call("rose",9)]},
    setup=>->(_,s){s.merge!(init.call.except("palette","chosen"))},
    finish=>->(_,s){[200,{},[JSON.generate(s["out"])+"\n"]]}
  }
  loops.each{|k|hooks[k]=->(_,s){s}}
  app=ShiftedFlows.bind(key,hooks)
  File.foreach("expected.jsonl") do |line|
    method,access,code,body=JSON.parse(line)
    next unless key.first==method
    status,_,chunks=app.call({"REQUEST_METHOD"=>method,"access"=>access})
    abort "different rows" unless code==status && chunks.join==body
  end
  env={"REQUEST_METHOD"=>"GET","access"=>"ok"}
  calls=0
  loops.each do |k|
    abort "partial" unless ShiftedFlows.bind(key,hooks.except(k)).call(env).first==501 && calls.zero?
  end
  [
    {"palette"=>[{"Rank"=>1}]},
    {"palette"=>[{"Code"=>"sky","Rank"=>"3"}]},
    {"palette"=>[{"Code"=>"sky","Rank"=>2**63}]},
    {"chosen"=>[{"Code"=>"sky","Rank"=>1},{"Rank"=>2}]},
    {"byRank"=>{1=>"yes"}},
    {"byCode"=>{}.compare_by_identity},
    {"byRank"=>{}.freeze},
    {"out"=>[].freeze}
  ].each do |change|
    data=init.call.merge(change)
    bad=hooks.merge(loops.to_h{|k|[k,->(*){data}]})
    abort "invalid row" unless ShiftedFlows.bind(key,bad).call(env).first==501
    abort "partial write" if change.key?("chosen") && data.fetch("byCode").key?("sky")
  end
end
`
