package sqllinks_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"testing"

	"github.com/s4na/shifter/internal/flows/rack"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/responses"
	"github.com/s4na/shifter/internal/sqllinks"
)

func TestAuthorizedReadChecksTheActualSQLiteResult(t *testing.T) {
	p := inspect(t, handlers, storage)
	dir := t.TempDir()
	save := func(sub string) func(map[string][]byte, error) {
		return func(files map[string][]byte, err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
			for name, data := range files {
				put(t, dir, sub+"/"+name, data)
			}
		}
	}
	save("queries")(queries.Generate("to-rails", p.queries, false))
	save("responses")(responses.Generate(p.replies, true))
	save("flows")(rack.Generate(p.plans))
	save("sql_links")(sqllinks.Generate(p.links))
	manifest, err := json.Marshal(p.plans.Flows[0])
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, "plan.json", manifest)
	const init = `
require_relative "flows/flows"
require_relative "sql_links/reads"
plan = JSON.parse(File.read("plan.json"))
`
	exerciseRead(t, dir, init)
}

func exerciseRead(t *testing.T, dir, init string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "ruby", "-e", init+exercise)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "RAILS_ENV=test")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
}

func TestRequireUnambiguousRead(t *testing.T) {
	for _, plans := range [][]sqllinks.Read{nil, {{Hook: "slot"}, {Hook: "slot"}}} {
		if _, err := sqllinks.Generate(sqllinks.Report{Reads: plans}); err == nil {
			t.Fatal("accepted empty or ambiguous read")
		}
	}
}

const exercise = `
binding = plan.fetch("binding")
keys = plan.fetch("hooks").to_h { |h| [h.fetch("kind"), h.fetch("key")] }
slot = keys.fetch("nil")
calls = 0
hooks = {
  keys.fetch("around") => lambda do |env, state, inner|
    next [403, {}, []] unless env["HTTP_X_PREVIEW"] == "yes"
    state[:area], state[:id] = 3, env.fetch("HTTP_X_ID")
    inner.call
  end,
  keys.fetch("finish") => ->(_env, state) { [200, {}, [state.fetch(slot).fetch("title")]] }
}
reader = ShiftedReads.hook(binding, slot) do |env, state, lookup|
  calls += 1
  lookup.call(state.fetch(:id), state.fetch(:area))
end
abort "unknown binding" if ShiftedReads.hook([], slot) {}
abort "unknown slot" if ShiftedReads.hook(binding, "missing") {}
abort "missing receiver" if ShiftedReads.hook(binding, slot)
env = {"REQUEST_METHOD"=>"GET", "HTTP_X_PREVIEW"=>"yes", "HTTP_X_ID"=>4}
app = ShiftedFlows.bind(binding, hooks.merge(slot=>reader))
abort "access check" unless app.call(env.merge("HTTP_X_PREVIEW"=>"no")).first == 403 && calls.zero?
abort "missing DB" unless app.call(env).first == 501
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
db = ActiveRecord::Base.connection
db.execute("CREATE TABLE samples(id INTEGER, area INTEGER, title TEXT)")
db.execute("INSERT INTO samples VALUES(4, 3, 'test'),(3, 4, 'swapped'),(5, 3, NULL)")
abort "bind order" unless app.call(env) == [200, {}, ["test"]]
abort "missing row" unless app.call(env.merge("HTTP_X_ID"=>9)).first == 404
abort "bad column" unless app.call(env.merge("HTTP_X_ID"=>5)).first == 404
begin
  app.call(env.merge("HTTP_X_ID"=>"4"))
  abort "invalid bind"
rescue ArgumentError
end
late = nil
skipped = ShiftedReads.hook(binding, slot) { |_, _, lookup| late = lookup; nil }
abort "missing lookup" unless ShiftedFlows.bind(binding, hooks.merge(slot=>skipped)).call(env).first == 501
begin
  late.call(4,3)
  abort "late query"
rescue ArgumentError
end
repeated = ShiftedReads.hook(binding, slot) { |_, _, lookup| 2.times { lookup.call(4,3) } }
begin
  ShiftedFlows.bind(binding, hooks.merge(slot=>repeated)).call(env)
  abort "repeated query"
rescue ArgumentError
end
db.execute("DROP TABLE samples")
abort "query error" unless app.call(env).first == 404
`
