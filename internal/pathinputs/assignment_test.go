package pathinputs_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/pathinputs"
	"github.com/s4na/shifter/internal/project"
	"github.com/s4na/shifter/internal/sqllinks"
)

func TestSplitOnlyTwoAdjacentAssignments(t *testing.T) {
	for _, tc := range []struct {
		declaration, lookup string
		ready               bool
	}{
		{`x := req.PathValue("slot")`, "err := check(x); if err!=nil", true},
		{`x := small(req,"slot")`, "if err:=check(x); err!=nil", true},
		{`x,_ := n.ParseInt(req.PathValue("slot"),10,64)`, "if err:=check(x); err!=nil", true},
		{`x := choose(req)`, "if err:=check(x); err!=nil", true},
		{`x := req.PathValue("slot")`, "audit(); if err:=check(x); err!=nil", false},
		{`audit(); x := req.PathValue("slot")`, "if err:=check(x); err!=nil", false},
		{`x := small(req,"slot")`, "if err:=check(x+1); err!=nil", false},
		{`x := small(req,"slot")`, "if err:=check(other); err!=nil", false},
		{`x := small(req,"slot")`, "if ok:=allowed(x); ok", false},
		{`x,parseErr := n.ParseInt(req.PathValue("slot"),10,64)`, "if err:=check(x); err!=nil", false},
		{`x := req.PathValue("slot")`, "x=other; if err:=check(x); err!=nil", false},
	} {
		body := tc.declaration + "; " + tc.lookup + "{fail(w);return};finish(w,x)"
		r := inspect(t, base, body)
		if len(r.Inputs) != 1 || r.Inputs[0].Ready != tc.ready {
			t.Fatal(body, r)
		}
	}
}

func TestInputStepRunsBeforeTheReadOnlyAfterAuthorization(t *testing.T) {
	src := t.TempDir()
	handler := strings.Replace(show, `id,err:=strconv.ParseInt(r.PathValue("slot"),10,64)
 if err!=nil{http.Error(w,"Invalid",400);return}`, `id,_:=strconv.ParseInt(r.PathValue("slot"),10,64)`, 1)
	save(t, src, map[string][]byte{"go.mod": []byte("module example.invalid/store\n"), "web/web.go": []byte(handler), "inventory/store.go": []byte(inventory)})
	p, err := project.Inspect(project.Options{Direction: "to-rails", Root: filepath.Join(src, "web"), SQLRoot: filepath.Join(src, "inventory")})
	if err != nil {
		t.Fatal(err)
	}
	plans := p.Parts["flows"].Report.(flows.Report).Flows
	reads := p.Parts["sql_links"].Report.(sqllinks.Report).Reads
	inputs := p.Parts["path_inputs"].Report.(pathinputs.Report).Inputs
	if len(p.Application.Endpoints) != 0 || len(plans) != 1 || len(reads) != 1 || len(inputs) != 1 ||
		!inputs[0].Ready || plans[0].Hooks[1].Kind != "input" || inputs[0].Hook != plans[0].Hooks[1].Key ||
		reads[0].Hook != plans[0].Hooks[2].Key || reads[0].Hook == inputs[0].Hook {
		t.Fatal(plans, reads, inputs)
	}
	files, err := p.Generate(true)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	save(t, root, files)
	run(t, root, inputBeforeRead)
}

const inputBeforeRead = `
require_relative "parts"
parts = JSON.parse(File.read("shifter-project.json")).fetch("parts")
flow = parts.dig("flows","report","flows").first
input = parts.dig("path_inputs","report","inputs").first
binding = flow.fetch("binding")
around, first, second, finish = flow.fetch("hooks").map { |h| h.fetch("key") }
events = []
key = input.fetch("key")
hooks = {
  around => lambda do |env, state, inner|
    events << :authorize
    next [403,{},[]] unless env["allow"]
    inner.call
  end,
  second => ShiftedReads.hook(binding,second) do |env, state, lookup|
    events << :read
    lookup.call(state.fetch(key).fetch("value"))
  end,
  finish => ->(env,state) { [200,{},[state.fetch(second).fetch("title")]] }
}
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
db = ActiveRecord::Base.connection
db.execute("CREATE TABLE goods(id INTEGER PRIMARY KEY, title TEXT)")
db.execute("INSERT INTO goods VALUES (7,'Cedar'),(0,'Other')")
env = {"REQUEST_METHOD"=>"GET", "action_dispatch.request.path_parameters"=>{slot:"7"}}
abort "missing hook" unless ShiftedFlows.bind(binding, hooks).call(env).first == 501 && events.empty?
hooks[first] = ShiftedPaths.hook(binding,key)
app = ShiftedFlows.bind(binding,hooks)
abort "denial" unless app.call(env).first == 403 && events == [:authorize]
env["allow"] = true
[[nil,501],["bad",501],["9223372036854775808",501],["9",404],["+007",200]].each do |text,status|
  events.clear
  env["action_dispatch.request.path_parameters"] = {slot:text}
  code, _, body = app.call(env)
  abort "status" unless code == status
  abort "body" if code == 200 && body.join != "Cedar"
  abort "order" unless events == (status == 501 ? [:authorize] : [:authorize,:read])
end
`
