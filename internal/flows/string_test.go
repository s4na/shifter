package flows_test

import "testing"

const directText = `package main
import(
 "net/http"
 "net/http/httptest"
 "os"
 "strings"
 "encoding/json"
)
func kind(r *http.Request)string{return r.Header.Get("X-Kind")}
func route(w http.ResponseWriter,r *http.Request){
 if "ready"!=kind(r){w.WriteHeader(409);return}
 if r.URL.Query().Get("mode")=="a +é"{w.WriteHeader(202);return}
 w.WriteHeader(204)
}
func main(){
 m:=http.NewServeMux()
 m.HandleFunc("GET /choose",route)
 for _,header:=range []string{"ready","other"}{
  for _,query:=range []string{
    "","mode","mode=&mode=a+%2B%C3%A9","mode=a+%2B%C3%A9&mode=b",
    "%6Dode=a%20%2b%c3%a9","mode=%ZZ&mode=a+%2B%C3%A9","mode=x;y&mode=a+%2B%C3%A9",
    "mode=a+%2B%FF","mode=a+%2B%C3%A9%",
    "mode=a+%2B%C3%A9"+strings.Repeat("&",9999),
    "mode=a+%2B%C3%A9"+strings.Repeat("&",10000),
  }{
   r:=httptest.NewRequest("GET","/choose?"+query,nil)
   r.Header.Set("X-Kind",header)
   w:=httptest.NewRecorder()
   m.ServeHTTP(w,r)
   json.NewEncoder(os.Stdout).Encode([]any{header,query,w.Code})
  }
 }
}
`

func TestDirectStringAndQueryGuards(t *testing.T) {
	t.Setenv("GODEBUG", "")
	report, replies := scan(t, directText)
	if len(report.Flows) != 1 || len(report.Issues) != 0 {
		t.Fatal(report)
	}
	f := report.Flows[0]
	if len(f.Hooks) != 2 || f.Hooks[0].Kind != "string" || f.Hooks[1].Kind != "query" || f.Steps[1].Query != "mode" {
		t.Fatal(f)
	}
	compare(t, report, replies, directText, `
require_relative "flows/flows"
plan=JSON.parse(File.read("report.json")).fetch("flows").first
key=plan.fetch("binding")
header,query=plan.fetch("hooks").map{|h|h.fetch("key")}
reads=0
hooks={
 header=>->(env,_){env["HTTP_X_KIND"]},
 query=>->(env,_){reads+=1;env["QUERY_STRING"]}
}
app=ShiftedFlows.bind(key,hooks)
File.foreach("expected.jsonl") do |line|
 kind,raw,code=JSON.parse(line)
 reads=0
 env={"REQUEST_METHOD"=>"GET","HTTP_X_KIND"=>kind,"QUERY_STRING"=>raw}
 abort "query #{raw.bytesize} bytes" unless app.call(env).first==code && reads==(kind=="ready" ? 1 : 0)
end
abort "missing result" unless app.call({}).first==501
abort "invalid result" unless app.call({"HTTP_X_KIND"=>"ready","QUERY_STRING"=>false}).first==501
`)
}
