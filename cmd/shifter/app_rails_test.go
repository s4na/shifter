package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestGenerateRailsApplication(t *testing.T) {
	dir := t.TempDir()
	appFile(t, dir, "api.go", `package sample
import ("database/sql"; "encoding/json"; "net/http"; "io")
var db *sql.DB
type Item struct{Active bool; Score *float64}
func main(){
 mux := http.NewServeMux()
 mux.HandleFunc("GET /items/private",guard(show))
 mux.HandleFunc("GET /items/{id}",show)
 mux.HandleFunc("GET /ready",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(http.StatusNoContent)})
 mux.HandleFunc("GET /banner",func(w http.ResponseWriter,r *http.Request){io.WriteString(w,"#{raise 'literal'}")})
 mux.HandleFunc("GET /static",func(w http.ResponseWriter,r *http.Request){
    send(w,201,map[string]string{"label":"#@example"})
 })
 http.ListenAndServe(":8000",mux)
}
func guard(f http.HandlerFunc) http.HandlerFunc {
 return func(w http.ResponseWriter,r *http.Request){if allowed(r){f(w,r)}}
}
func send(w http.ResponseWriter,code int,v any){
 w.Header().Set("Content-Type","application/json")
 w.WriteHeader(code)
 json.NewEncoder(w).Encode(v)
}
func show(w http.ResponseWriter,r *http.Request){
 var item Item
 err := db.QueryRow("SELECT active, score FROM items WHERE id = ?",r.PathValue("id")).Scan(&item.Active,&item.Score)
 if err == sql.ErrNoRows {send(w,404,"gone");return}
 if err != nil {send(w,503,"busy");return}
 send(w,200,item)
}
`)
	dest := filepath.Join(t.TempDir(), "generated")
	if err := run([]string{"app", "to-rails", dir, dest}); err == nil {
		t.Fatal("unknown wrapper accepted")
	}
	if err := run([]string{"app", "--partial", "to-rails", dir, dest}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"routes.json", "shifter.json"} {
		if err := os.Remove(filepath.Join(dest, name)); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "ruby", "-e", `
require "sqlite3"
db = SQLite3::Database.new(ENV.fetch("SHIFTER_DB"))
db.execute_batch("CREATE TABLE items (id INTEGER PRIMARY KEY, active INTEGER, score REAL);
  INSERT INTO items VALUES (1,1,NULL),(2,0,3.5),(3,NULL,NULL);")
db.close
require_relative "config/environment"
h = Rack::MockRequest.new(Rails.application)
[
 ["/items/1",200,{"Active"=>true, "Score"=>nil}],
 ["/items/2",200,{"Active"=>false, "Score"=>3.5}],
 ["/items/3",503,"busy"],
 ["/items/1%20OR%201",404,"gone"],
 ["/items/private",501,nil],
 ["/ready",204,nil],
 ["/static",201,{"label"=>'#@example'}]
].each do |path,code,want|
 r = h.get(path, "HTTP_HOST"=>"localhost")
 raise [path,r.status,r.body].inspect unless r.status == code
 if want
   raise path unless r["Content-Type"] == "application/json" && r.body.end_with?("\n") && JSON.parse(r.body) == want
 else
   raise path unless r.body.empty?
 end
end
raise unless h.get("/banner", "HTTP_HOST"=>"localhost").body == %q(#{raise 'literal'})
`)
	cmd.Dir = dest
	cmd.Env = append(os.Environ(), "SHIFTER_DB="+filepath.Join(t.TempDir(), "test.db"), "RAILS_ENV=test")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}
