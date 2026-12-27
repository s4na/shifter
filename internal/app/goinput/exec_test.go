package goinput

import (
	"strings"
	"testing"
)

const commandHandler = `package web
import("database/sql";"net/http")
type API struct{ db *sql.DB }
func (a API) register(){ http.HandleFunc("DELETE /things/{id}",a.remove) }
func (a API) remove(w http.ResponseWriter,r *http.Request){
 res,err:=a.db.ExecContext(r.Context(),"DELETE FROM things WHERE id = ?",r.PathValue("id"))
 if err!=nil{http.Error(w,"db",http.StatusConflict);return}
 count,err:=res.RowsAffected()
 if err!=nil{http.Error(w,"db",http.StatusConflict);return}
 if count==0{http.NotFound(w,r);return}
 w.WriteHeader(http.StatusNoContent)
}`

func TestExecAndZeroRows(t *testing.T) {
	got := goTestApp(t, commandHandler)
	if len(got.Endpoints) != 1 || len(got.Issues) != 0 {
		t.Fatal(got)
	}
	ep := got.Endpoints[0]
	x := ep.Exec
	if ep.Status != 204 || x == nil || x.Zero == nil || x.Zero.Status != 404 || x.Failure.Status != 409 || *x.Failure.Message != "db" || x.Bindings[0].Path != "id" {
		t.Fatal(ep)
	}
}

func TestRejectPartialExec(t *testing.T) {
	for _, tc := range [][2]string{
		{"DELETE /", "GET /"},
		{"res,err:=", "authorize(r);res,err:="},
		{"*sql.DB", "*sql.Tx"},
		{"ExecContext(r.Context(),", "ExecContext(other(),"},
		{"DELETE FROM things WHERE id = ?", "DELETE FROM things; DELETE FROM things WHERE id = ?"},
		{"id = ?", "id = ? OR 1"},
		{`PathValue("id")`, `PathValue("other")`},
		{"err!=nil", "err==nil"},
		{"return}", "}"},
		{"http.NotFound(w,r)", "http.NotFound(w,other)"},
		{"res.RowsAffected()", "res.LastInsertId()"},
		{"count==0", "count==1"},
		{"count==0", "other==0"},
		{"http.StatusConflict);return}", "http.StatusBadRequest);return}"},
		{"http.StatusNoContent", "http.StatusNotFound"},
		{"w.WriteHeader", "publish();w.WriteHeader"},
	} {
		src := strings.Replace(commandHandler, tc[0], tc[1], 1)
		got := goTestApp(t, src)
		if src == commandHandler || len(got.Endpoints) != 0 || len(got.Issues) == 0 {
			t.Errorf("%q: %+v", tc, got)
		}
	}
}

func TestExecInitializers(t *testing.T) {
	for _, body := range []string{
		`if _,e:=a.db.Exec("DELETE FROM things WHERE id=?",r.PathValue("id"));e!=nil{w.WriteHeader(500);return}`,
		`res,e:=a.db.Exec("DELETE FROM things WHERE id=?",r.PathValue("id"))
 if e!=nil{http.Error(w,"failed",500);return}
 if n,_:=res.RowsAffected();n==0{w.WriteHeader(404);return}`,
	} {
		src := commandHandler[:strings.Index(commandHandler, " res,err:=")] + body + "\nw.WriteHeader(204)\n}"
		if got := goTestApp(t, src); len(got.Endpoints) != 1 || got.Endpoints[0].Exec == nil {
			t.Errorf("%s: %+v", body, got)
		}
	}
}
