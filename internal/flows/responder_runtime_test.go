package flows_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/flows/rack"
)

func TestOneResponderReceivesOnlyTheCheckedError(t *testing.T) {
	report, _ := scan(t, guarded)
	files, err := rack.Generate(report)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), source, 0600); err != nil {
			t.Fatal(err)
		}
	}
	plan, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "calls.json"), plan, 0600); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"web.go": guarded, "main.go": liveExample} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	want := run(t, dir, "go", "run", "web.go", "main.go")
	if err := os.WriteFile(filepath.Join(dir, "expected.jsonl"), want, 0600); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "ruby", "-e", sharedExercise)
}

// Run only this synthetic fixture. The Go reference records execution order
// as well as each HTTP reply so an extra, missing or premature effect fails.
const liveExample = `package main
import (
 "encoding/json"
 "errors"
 "net/http"
 "net/http/httptest"
 "os"
 "strings"
)
var stage int
var events []string
func protect(next http.HandlerFunc)http.HandlerFunc{
 return func(w http.ResponseWriter,r *http.Request){
  events=append(events,"guard")
  if stage<0{w.WriteHeader(403);return}
  next(w,r)
 }
}
func attempt(name string,n int)error{
 events=append(events,name)
 if stage==n{return errors.New("detail")}
 return nil
}
func check()error{return attempt("first",1)}
func load()error{return attempt("second",2)}
func record(error){events=append(events,"respond")}
func send(http.ResponseWriter){events=append(events,"send")}
func finish(w http.ResponseWriter){events=append(events,"finish");w.WriteHeader(200)}
func main(){
 m:=http.NewServeMux()
 server{}.register(m)
 for _,method:=range []string{"GET","POST"}{
  for stage=-1;stage<=2;stage++{
   events=nil
   w:=httptest.NewRecorder()
   m.ServeHTTP(w,httptest.NewRequest(method,"/show",nil))
   headers:=map[string]string{}
   for k,v:=range w.Result().Header{headers[strings.ToLower(k)]=v[0]}
   json.NewEncoder(os.Stdout).Encode([]any{method,stage,w.Code,headers,w.Body.String(),events})
  }
 }
}
`

const sharedExercise = `
require_relative "flows"
plans = JSON.parse(File.read("calls.json")).fetch("flows")
events = []
respond = lambda do |env, state, error|
  abort "state" unless state.fetch(:access)
  abort "wrong value" unless error.equal?(env.fetch("problem"))
  events << :respond
  [503, {"content-type" => "text/plain; charset=utf-8", "x-content-type-options" => "nosniff"}, ["Try later\n"]]
end
plans.each do |plan|
  binding = plan.fetch("binding")
  calls = plan.fetch("hooks").select { |h| h.key?("responder") }
  responders = {calls.first.fetch("responder") => respond}
  first, second = plan.fetch("hooks").select { |h| h.fetch("kind") == "nil" }
  finish = plan.fetch("hooks").find { |h| h.fetch("kind") == "finish" && !h.key?("responder") }
  action = plan.fetch("hooks").find { |h| h.fetch("kind") == "run" }
  hooks = {
    plan.fetch("wrapper") => lambda do |env, state, inner|
      events << :guard
      next [403, {}, []] unless env["access"]
      state[:access] = true
      inner.call
    end,
    first.fetch("key") => lambda do |env, state|
      events << :first
      {"problem" => env["stage"] == 1 ? env.fetch("problem") : nil}
    end,
    second.fetch("key") => lambda do |env, state|
      events << :second
      {"problem" => env["stage"] == 2 ? env.fetch("problem") : nil}
    end,
    action.fetch("key") => ->(env, state) { events << :send },
    finish.fetch("key") => ->(env, state) { events << :finish; [200, {}, []] }
  }
  env = {"access" => true, "problem" => RuntimeError.new("detail")}
  events.clear
  abort "missing responder" unless ShiftedFlows.bind(binding, hooks).call(env).first == 501
  abort "wrong responder" unless ShiftedFlows.bind(binding, hooks, "other" => respond).call(env).first == 501
  abort "missing guard" unless ShiftedFlows.bind(binding, hooks.except(plan.fetch("wrapper")), responders).call(env).first == 501
  abort "invalid override" unless ShiftedFlows.bind(binding, hooks.merge(calls.first.fetch("key") => nil), responders).call(env).first == 501
  abort "preflight ran a hook" unless events.empty?

  app = ShiftedFlows.bind(binding, hooks, responders)
  seen = 0
  File.foreach("expected.jsonl") do |line|
    method, stage, code, headers, body, sequence = JSON.parse(line)
    next unless method == binding.first
    events.clear
    status, fields, chunks = app.call(env.merge("stage" => stage, "access" => stage >= 0))
    actual = [status, fields, chunks.join, events.map(&:to_s)]
    abort "mismatch #{actual.inspect}" unless actual == [code, headers, body, sequence]
    seen += 1
  end
  abort "missing cases" unless seen == 4
  events.clear
  local = hooks.merge(calls.first.fetch("key") => ->(env, state) { [409, {}, []] })
  local_app = ShiftedFlows.bind(binding, local, responders)
  abort "override" unless local_app.call(env.merge("stage"=>1)).first == 409 && events == [:guard,:first]
  events.clear
  malformed = hooks.merge(first.fetch("key") => ->(env, state) { {} })
  abort "missing result" unless ShiftedFlows.bind(binding, malformed, responders).call(env).first == 501 && events == [:guard]
end
`
