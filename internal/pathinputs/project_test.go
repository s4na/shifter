package pathinputs_test

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/pathinputs"
	"github.com/s4na/shifter/internal/project"
)

const inventory = `package inventory
import("context";"database/sql")
type Store struct{ db *sql.DB }
func (s *Store) Title(ctx context.Context,id int64)(string,error){
 var title string
 err:=s.db.QueryRowContext(ctx,"SELECT title FROM goods WHERE id = ?",id).Scan(&title)
 return title,err
}`

const show = `package web
import("net/http";"strconv";"fmt";"example.invalid/store/inventory")
type server struct{ db *inventory.Store }
func preview(next http.HandlerFunc)http.HandlerFunc{
 return func(w http.ResponseWriter,r *http.Request){
  if r.Header.Get("X-Preview")!="yes"{w.WriteHeader(403);return}
  next(w,r)
 }
}
func (s server) show(w http.ResponseWriter,r *http.Request){
 id,err:=strconv.ParseInt(r.PathValue("slot"),10,64)
 if err!=nil{http.Error(w,"Invalid",400);return}
 title,err:=s.db.Title(r.Context(),id)
 if err!=nil{http.NotFound(w,r);return}
 fmt.Fprint(w,title)
}
func (s server) mount(m *http.ServeMux){
 m.HandleFunc("GET /goods/{slot}",preview(s.show))
}`

func TestRailsRoutesOnlyAuthorizedNumbersToSQLite(t *testing.T) {
	src := t.TempDir()
	save(t, src, map[string][]byte{"go.mod": []byte("module example.invalid/store\n"), "web/web.go": []byte(show), "inventory/store.go": []byte(inventory)})
	p, err := project.Inspect(project.Options{
		Direction: "to-rails", Root: filepath.Join(src, "web"), SQLRoot: filepath.Join(src, "inventory"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Application.Endpoints) != 0 || p.Parts["path_inputs"].Converted != 1 || p.Parts["sql_links"].Converted != 1 {
		t.Fatal(p.Parts)
	}
	report := p.Parts["path_inputs"].Report.(pathinputs.Report)
	if !report.Inputs[0].Ready {
		t.Fatal(report)
	}
	if _, err := p.Generate(false); err == nil {
		t.Fatal("expected incomplete handler")
	}
	files, err := p.Generate(true)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	save(t, root, files)
	run(t, root, `
require_relative "config/environment"
require "rack/mock"
client=Rack::MockRequest.new(Rails.application)
abort "implicitly connected" unless client.get("/goods/7","HTTP_X_PREVIEW"=>"yes").status == 501
`)
	name := "config/handlers.rb"
	files[name] = bytes.Replace(files[name], []byte("HANDLERS = {}.freeze"), []byte(integrate), 1)
	save(t, root, map[string][]byte{name: files[name]})
	run(t, root, request)
}

const integrate = `
  require_relative "../parts"
  parts = JSON.parse(File.read(File.expand_path("../shifter-project.json", __dir__))).fetch("parts")
  plan = parts.dig("flows","report","flows").fetch(0)
  input = parts.dig("path_inputs","report","inputs").fetch(0)
  read = parts.dig("sql_links","report","reads").fetch(0)
  binding = plan.fetch("binding")
  key = input.fetch("key")
  slot = read.fetch("hook")
  finish = plan.fetch("hooks").find { |h| h.fetch("kind") == "finish" }
  EVENTS = []
  hooks = {
    plan.fetch("wrapper") => lambda do |env, state, inner|
      EVENTS << :guard
      next [403, {}, []] unless env["HTTP_X_PREVIEW"] == "yes"
      inner.call
    end,
    input.fetch("hook") => ShiftedPaths.hook(binding,key),
    slot => ShiftedReads.hook(binding,slot) do |env,state,lookup|
      id = state.fetch(key).fetch("value")
      EVENTS << id
      lookup.call(id)
    end,
    finish.fetch("key") => lambda do |env,state|
      [200, {"content-type"=>"text/plain"}, [state.fetch(slot).fetch("title")]]
    end
  }
  HANDLERS = {binding => ShiftedFlows.bind(binding, hooks)}.freeze
`

const request = `
require_relative "config/environment"
require "rack/mock"
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
db = ActiveRecord::Base.connection
db.execute("CREATE TABLE goods(id INTEGER PRIMARY KEY, title TEXT)")
db.execute("INSERT INTO goods VALUES (7,'Cedar'),(-8,'Ash')")
client = Rack::MockRequest.new(Rails.application)
events = ShiftedHandlers::EVENTS
abort "denial" unless client.get("/goods/7").status == 403 && events == [:guard]
[
 ["7?slot=9",200,"Cedar",7],
 ["%2B007",200,"Cedar",7],
 ["-8",200,"Ash",-8],
 ["9?slot=7",404,"404 page not found\n",9],
 ["8x?slot=7",400,"Invalid\n",nil],
 ["9223372036854775808",400,"Invalid\n",nil],
 ["-9223372036854775809",400,"Invalid\n",nil]
].each do |text, status, body, id|
  events.clear
  reply = client.get("/goods/"+text,"HTTP_X_PREVIEW"=>"yes")
  actual = [reply.status, reply.body, events]
  abort "unexpected #{actual.inspect}" unless actual == [status,body,[:guard,id].compact]
end
`
