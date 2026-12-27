package flows_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/flows/rack"
	"github.com/s4na/shifter/internal/responses"
)

// Only this independent synthetic program is executed. The analyzer never
// loads a source application or evaluates code found in a handler.
const sample = `package main
import (
 "encoding/json"
 "fmt"
 "net/http"
 "net/http/httptest"
 "os"
 "strings"
)
type token struct{ mode string }
func gate(next func(http.ResponseWriter,*http.Request,token)) http.HandlerFunc{
 return func(w http.ResponseWriter,r *http.Request){
  mode:=r.Header.Get("X-Mode")
  if mode=="denied" {w.WriteHeader(403);return}
  next(w,r,token{mode})
 }
}
func check(t token) error{
 if t.mode=="busy"{return fmt.Errorf("busy")}
 return nil
}
func label(t token)string{
 if t.mode=="move"{return "#{raise 'unsafe'}"}
 return t.mode
}
func show(w http.ResponseWriter,r *http.Request,t token){
 if err:=check(t);err!=nil {http.Error(w,"Try later",409);return}
 visible:=t.mode!="missing"
 if !visible {http.NotFound(w,r);return}
 if name:=label(t);name=="#{raise 'unsafe'}" {http.Redirect(w,r,"/next",303);return}
 if r.Method=="HEAD"{w.WriteHeader(204);return}
 answer:="plain"
 if strings.HasPrefix(t.mode,"first") {answer="first"}
 fmt.Fprint(w,answer)
}
func main(){
 m:=http.NewServeMux()
 m.HandleFunc("GET /sample",gate(show))
 m.HandleFunc("POST /sample",gate(show))
 for _,method:=range []string{"GET","POST","HEAD"}{
  for _,mode:=range []string{"denied","busy","missing","move","first edition","other"}{
   r:=httptest.NewRequest(method,"/sample",nil)
   r.Header.Set("X-Mode",mode)
   w:=httptest.NewRecorder()
   m.ServeHTTP(w,r)
   headers:=map[string]string{}
   for k,v:=range w.Result().Header{headers[strings.ToLower(k)]=v[0]}
   body:=w.Body.String()
   if method=="HEAD"{body=""}
   json.NewEncoder(os.Stdout).Encode([]any{method,mode,w.Code,headers,body})
  }
 }
}
`

func run(t *testing.T, dir, command string, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), command, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", command, err, out)
	}
	return out
}

func TestGeneratedFlowMatchesAuthorizedAndDeniedRequests(t *testing.T) {
	report, replies := scan(t, sample)
	if len(report.Flows) != 2 || len(report.Issues) != 0 {
		t.Fatal(report)
	}
	if len(replies.Issues) != 1 {
		t.Fatal("expected dynamic finish", replies)
	}
	compare(t, report, replies, sample, rackCheck)
}

func compare(t *testing.T, report flows.Report, replies responses.Report, source, check string) {
	t.Helper()
	files, err := rack.Generate(report)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name string, body []byte) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("web.go", []byte(source))
	write("expected.jsonl", run(t, dir, "go", "run", "web.go"))
	write("flows/flows.rb", files["flows.rb"])
	if len(replies.Responses) > 0 {
		parts, err := responses.Generate(replies, true)
		if err != nil {
			t.Fatal(err)
		}
		write("responses/responses.rb", parts["responses.rb"])
	}
	write("report.json", data)
	run(t, dir, "ruby", "-e", check)
}

const rackCheck = `
require "rack/mock"
require "rack/lint"
require_relative "flows/flows"
plans = JSON.parse(File.read("report.json")).fetch("flows")
calls = 0
clients = {}
plans.each do |plan|
  key = plan.fetch("binding")
  names = plan.fetch("hooks").to_h { |hook| [hook.fetch("kind"), hook.fetch("key")] }
  abort "missing wrapper" unless names.fetch("around") == plan.fetch("wrapper")
  hooks = {
    names.fetch("around") => lambda do |env, state, inner|
      calls += 1
      abort "state leaked" unless state.empty?
      state[:mode] = env.fetch("HTTP_X_MODE")
      next [403, {}, []] if state[:mode] == "denied"
      inner.call
    end,
    names.fetch("nil") => ->(_env, state) { {"err" => state.fetch(:mode) == "busy" ? false : nil} },
    names.fetch("bool") => ->(_env, state) { {"visible" => state[:mode] != "missing"} },
    names.fetch("text") => ->(_env, state) { {"name" => state[:mode] == "move" ? '#{raise \'unsafe\'}' : ""} },
    names.fetch("predicate") => lambda do |_env, state|
      abort "statement order" unless state[:answer] == "plain"
      state[:mode].start_with?("first")
    end,
    names.fetch("finish") => ->(_env, state) { [200, {"content-type" => "text/plain; charset=utf-8"}, [state.fetch(:answer)]] }
  }
  runs = plan["hooks"].select { |h| h["kind"] == "run" }
  abort "missing branch" unless runs.size == 2
  hooks[runs[0]["key"]] = ->(_env, state) { state[:answer] = "plain" }
  hooks[runs[1]["key"]] = ->(_env, state) { state[:answer] = "first" }
  env = {"REQUEST_METHOD"=>"GET", "HTTP_X_MODE"=>"other"}
  hooks.each_key do |missing|
    app = ShiftedFlows.bind(key, hooks.reject { |key, _| key == missing })
    abort "incomplete handler ran" unless app.call(env) == [501, {}, []] && calls.zero?
  end
  abort "unknown handler" unless ShiftedFlows.bind(["unknown"], hooks).call(env).first == 501
  clients[key.first] = Rack::MockRequest.new(Rack::Lint.new(ShiftedFlows.bind(key, hooks)))
  hooks.clear
end
File.foreach("expected.jsonl") do |line|
  method, mode, status, headers, body = JSON.parse(line)
  client = clients.fetch(method == "HEAD" ? "GET" : method)
  reply = client.request(method, "/sample", "HTTP_X_MODE" => mode)
  actual = [reply.status, reply.headers.to_h, reply.body]
  abort "#{method} #{mode}: #{actual.inspect}" unless actual == [status, headers, body]
end
abort "wrapper count" unless calls == 18
`

func TestInvalidHookOutputCannotFallThrough(t *testing.T) {
	r, _ := scan(t, one(`
		if err:=update();err!=nil { fail(w);return }
		if approved() { finish(w);return }
		fallback(w)
`))
	files, err := rack.Generate(r)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "flows.rb"), files["flows.rb"], 0600); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(r.Flows[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "report.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "ruby", "-e", `
require_relative "flows"
plan = JSON.parse(File.read("report.json"))
binding = plan.fetch("binding")
make = lambda do |result, decision, finish|
  hooks = plan.fetch("hooks").to_h do |h|
    [h.fetch("key"), ->(*_) {
      case h.fetch("kind")
      when "nil" then result
      when "predicate" then decision
      when "finish" then finish
      else abort "unexpected hook"
      end
    }]
  end
  ShiftedFlows.bind(binding, hooks).call({}).first
end
ok = [200, {}, []]
abort "missing value" unless make.call({}, true, ok) == 501
abort "truthy predicate" unless make.call({"err"=>nil}, "yes", ok) == 501
abort "wrapped predicate" unless make.call({"err"=>nil}, [true, nil], ok) == 501
abort "no response" unless make.call({"err"=>nil}, true, nil) == 501
abort "lost finish" unless make.call({"err"=>nil}, true, ok) == 200
`)
}
