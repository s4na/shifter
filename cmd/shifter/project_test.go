package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func projectFile(t *testing.T, root, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func projectProcess(t *testing.T, root string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), args[0], args[1:]...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local", "RAILS_ENV=test")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", args[0], err, b)
	}
}

func TestGoProjectWithManualAndGeneratedHandlers(t *testing.T) {
	root := t.TempDir()
	appFile(t, root, "config/routes.rb", `Rails.application.routes.draw do
  get "/tags/private", to: "tags#restricted"
  get "/tags/:id", to: "tags#show"
  get "/closed", to: "tags#closed"
end`)
	appFile(t, root, "app/controllers/tags_controller.rb", `class TagsController < ActionController::API
  def restricted
    require_membership
    render plain: "members"
  end
  def show
    head :accepted
  end
  def closed
    require_admin
    head :ok
  end
  def input
    params.require(:tag).permit(:label)
  end
end`)
	dest := filepath.Join(t.TempDir(), "export")
	if err := run([]string{"project", "to-go", root, dest}); err == nil {
		t.Fatal("untranslated actions accepted")
	}
	if err := run([]string{"project", "--partial", "to-go", root, dest}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"app", "to-rails", dest}); err == nil {
		t.Fatal("editable project treated as reversible")
	}
	if err := run([]string{"project", "--partial", "to-go", root, dest}); err == nil {
		t.Fatal("reused output")
	}
	var report struct {
		Application struct{ Routes, Endpoints []any }
		Parts       map[string]struct{ Converted int }
	}
	if err := json.Unmarshal([]byte(projectFile(t, dest, "shifter-project.json")), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Application.Routes) != 3 || len(report.Application.Endpoints) != 1 || report.Parts["params"].Converted != 1 {
		t.Fatal(report)
	}
	projectFile(t, dest, "parts/params/params.go")
	handlers := projectFile(t, dest, "handlers.go")
	appFile(t, dest, "handlers.go", strings.Replace(handlers, "map[Binding]http.Handler{}", `map[Binding]http.Handler{
  {"GET","/tags/private","tags#restricted"}: http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
    if r.Header.Get("X-Test-Role")!="member"{w.WriteHeader(403);return}
    w.WriteHeader(204)
  }),
 }`, 1))
	appFile(t, dest, "main_test.go", `package main
import("net/http/httptest";"testing")
func TestHandlers(t *testing.T){
 h,err:=Handler(nil)
 if err!=nil{t.Fatal(err)}
 for _,tc:=range []struct{path,role string;status int}{
 {"/tags/private","",403},{"/tags/private","member",204},{"/tags/7","",202},{"/closed","",501},
 }{
  w:=httptest.NewRecorder()
  r:=httptest.NewRequest("GET",tc.path,nil)
  r.Header.Set("X-Test-Role",tc.role)
  h.ServeHTTP(w,r)
  if w.Code!=tc.status{t.Fatal(tc,w.Code)}
 }
}`)
	projectProcess(t, dest, "go", "test", "-mod=readonly", "./...")
}

func TestRailsProjectWithNamedTableAndSeparateSQL(t *testing.T) {
	web, db := t.TempDir(), t.TempDir()
	appFile(t, web, "routes.go", `package web
type Route struct { Method, Path, Target string }
var Rules = []Route{
 {Method:"GET",Path:"/tags/:id",Target:"lookup"},
 {Method:"POST",Path:"/tags",Target:"insert"},
}`)
	appFile(t, db, "tags.go", `package tags
import "database/sql"
func show(db *sql.DB,id int64) {
 db.QueryRow("SELECT label FROM tags WHERE id = ?",id)
}
func add(db *sql.DB,label string) {
 db.Exec("INSERT INTO tags (label) VALUES (?)",label)
}`)
	appFile(t, db, "schema.sql", "CREATE TABLE tags (id INTEGER PRIMARY KEY, label TEXT NOT NULL);")
	dest := filepath.Join(t.TempDir(), "rails")
	if err := run([]string{"project", "--table", "Rules", "--partial", "--schema", filepath.Join(db, "schema.sql"), "--sql-root", db, "to-rails", web, dest}); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"queries", "mutations", "records"} {
		projectFile(t, dest, "parts/"+part+"/shifted_"+part+".rb")
	}
	handlers := projectFile(t, dest, "config/handlers.rb")
	appFile(t, dest, "config/handlers.rb", strings.Replace(handlers, "HANDLERS = {}.freeze", `HANDLERS = {
    ["GET","/tags/:id","lookup"] => ->(env){
      id=env.fetch("action_dispatch.request.path_parameters").fetch(:id)
      [200, {"content-type"=>"text/plain"}, [id]]
    }
  }.freeze`, 1))
	projectProcess(t, dest, "ruby", "-e", `require_relative "config/environment"
require_relative "parts"
abort unless defined?(ShiftedRecords) && defined?(ShiftedQueries) && defined?(ShiftedMutations)
client = Rack::MockRequest.new(Rails.application)
response = client.get("/tags/2")
abort response.inspect unless response.status == 200 && response.body == "2"
abort unless client.post("/tags").status == 501`)
}

func TestRejectInconsistentProjectArguments(t *testing.T) {
	for _, args := range [][]string{{"project", "--partial", "to-go", "."}, {"project", "--schema", "x", "to-go", "."}, {"project", "--table", "Rules", "to-go", "."}, {"project", "invalid", "."}, {"project", "--bad", "to-go", "."}} {
		if err := run(args); err == nil {
			t.Error(args)
		}
	}
}
