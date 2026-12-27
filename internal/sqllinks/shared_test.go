package sqllinks_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	generator "github.com/s4na/shifter/internal/project"
)

// A shared response must receive the actual query error. Missing wiring
// and denied requests must not reach the query at all.
func TestSharedResponseForReviewedRead(t *testing.T) {
	root := t.TempDir()
	web := strings.Replace(handlers, "http.NotFound(w,r)", "s.problem(w,err)", 1) + `
func (s server) problem(w http.ResponseWriter, err error) {
 audit(err)
 http.Error(w,"Lookup failed",500)
}
`
	put(t, root, "go.mod", []byte("module example.invalid/desk\n"))
	put(t, root, "inventory/db.go", []byte(storage))
	put(t, root, "web/handlers.go", []byte(web))
	p, err := generator.Inspect(generator.Options{Direction: "to-rails", Root: filepath.Join(root, "web"), SQLRoot: filepath.Join(root, "inventory")})
	if err != nil {
		t.Fatal(err)
	}
	files, err := p.Generate(true)
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	for name, code := range files {
		put(t, dest, name, code)
	}
	cmd := exec.CommandContext(t.Context(), "ruby", "-e", sharedQuery)
	cmd.Dir = dest
	cmd.Env = append(os.Environ(), "RAILS_ENV=test")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
}

const sharedQuery = `
require_relative "parts"
report = JSON.parse(File.read("shifter-project.json")).fetch("parts")
read = report.fetch("sql_links").fetch("report").fetch("reads").fetch(0)
binding = read.fetch("binding")
key = read.fetch("hook")
plan = report.fetch("flows").fetch("report").fetch("flows").find { |p| p.fetch("binding") == binding }
respond = plan.fetch("hooks").find { |h| h.key?("responder") }
finish = plan.fetch("hooks").find { |h| h.fetch("kind") == "finish" && !h.key?("responder") }
events = []
hooks = {
  plan.fetch("wrapper") => lambda do |env, state, inner|
    events << :access
    next [403, {}, []] unless env["HTTP_X_PREVIEW"] == "yes"
    inner.call
  end,
  key => ShiftedReads.hook(binding, key) do |env, state, lookup|
    events << :query
    lookup.call(4, 3)
  end,
  finish.fetch("key") => ->(env, state) { [200, {}, [state.fetch(key).fetch("title")]] }
}
handlers = {
  respond.fetch("responder") => lambda do |env, state, error|
    abort "wrong error" unless error.equal?(state.fetch(key).fetch("err"))
    events << error.class
    [500, {"content-type"=>"text/plain; charset=utf-8", "x-content-type-options"=>"nosniff"}, ["Lookup failed\n"]]
  end
}
allowed = {"HTTP_X_PREVIEW"=>"yes"}
abort "missing response" unless ShiftedFlows.bind(binding, hooks).call(allowed).first == 501 && events.empty?
app = ShiftedFlows.bind(binding, hooks, handlers)
abort "denied" unless app.call({}).first == 403 && events == [:access]
events.clear
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
db = ActiveRecord::Base.connection
db.execute("CREATE TABLE samples(id INTEGER, area INTEGER, title TEXT)")
abort "missing row" unless app.call(allowed).first == 500 && events == [:access,:query,ShiftedReads::NoRows]
events.clear
db.execute("INSERT INTO samples VALUES(4,3,'value')")
abort "success" unless app.call(allowed) == [200, {}, ["value"]] && events == [:access,:query]
`
