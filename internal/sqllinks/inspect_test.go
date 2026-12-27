package sqllinks_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/layers"
	"github.com/s4na/shifter/internal/mutations"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/responses"
	"github.com/s4na/shifter/internal/routes/gohandler"
	"github.com/s4na/shifter/internal/routes/discovery"
	"github.com/s4na/shifter/internal/sqllinks"
)

const storage = `package inventory
import (
 "context"
 "database/sql"
)
type Store struct{ db *sql.DB }
func (s *Store) Label(ctx context.Context, area, id int64)(string,error) {
 var title string
 err:=s.db.QueryRowContext(ctx,"SELECT title FROM samples WHERE id = ? AND area = ?",id,area).Scan(&title)
 return title,err
}
func (s *Store) Rename(ctx context.Context, id int64, name string)error{
 _,err:=s.db.ExecContext(ctx,"UPDATE samples SET title = ? WHERE id = ?",name,id)
 return err
}
`

const handlers = `package web
import (
 "net/http"
 "fmt"
 data "example.invalid/desk/inventory"
)
type server struct{ db *data.Store }
type viewer struct{ Area, ID int64 }
func preview(next func(http.ResponseWriter,*http.Request,viewer)) http.HandlerFunc{
 return func(w http.ResponseWriter,r *http.Request){
  if r.Header.Get("X-Preview")!="yes"{w.WriteHeader(403);return}
  next(w,r,viewer{3,4})
 }
}
func (s server) page(w http.ResponseWriter,r *http.Request,v viewer){
 title,err:=s.db.Label(r.Context(),v.Area,v.ID)
 if err!=nil{http.NotFound(w,r);return}
 fmt.Fprint(w,title)
}
func (s server) title(r *http.Request, value viewer)(string,error){
 label,err:=s.db.Label(r.Context(),value.Area,value.ID)
 return label,err
}
func (s server) through(w http.ResponseWriter,r *http.Request,v viewer){
 name,err:=s.title(r,v)
 if err!=nil{http.NotFound(w,r);return}
 fmt.Fprint(w,name)
}
func (s server) write(w http.ResponseWriter,r *http.Request,v viewer){
 err:=s.db.Rename(r.Context(),v.ID,r.FormValue("label"))
 if err!=nil{http.Error(w,"failed",500);return}
 w.WriteHeader(204)
}
func (s server) setup(m *http.ServeMux){
 m.HandleFunc("GET /sample",preview(s.page))
 m.HandleFunc("GET /other",preview(s.through))
 m.HandleFunc("POST /edit",preview(s.write))
}
`

type project struct {
	links   sqllinks.Report
	plans   flows.Report
	replies responses.Report
	queries queries.Report
}

func put(t *testing.T, root, name string, src []byte) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, src, 0600); err != nil {
		t.Fatal(err)
	}
}

func inspect(t *testing.T, web, db string) project {
	t.Helper()
	root := t.TempDir()
	put(t, root, "go.mod", []byte("module example.invalid/desk\n"))
	put(t, root, "web/handlers.go", []byte(web))
	put(t, root, "inventory/db.go", []byte(db))
	w, q := filepath.Join(root, "web"), filepath.Join(root, "inventory")
	pkg, err := gohandler.Read(w)
	if err != nil {
		t.Fatal(err)
	}
	r, err := discovery.Go(w)
	if err != nil {
		t.Fatal(err)
	}
	reads, err := queries.Go(q)
	if err != nil {
		t.Fatal(err)
	}
	writes, err := mutations.Go(q)
	if err != nil {
		t.Fatal(err)
	}
	replies := responses.Inspect(pkg)
	plans := flows.Inspect(pkg, r.Routes, replies)
	parts := map[string]layers.Inspection{"queries": {Report: reads}, "mutations": {Report: writes}}
	links, err := sqllinks.Inspect(w, q, pkg.GoPackage, plans.Flows, parts)
	if err != nil {
		t.Fatal(err)
	}
	return project{links, plans, replies, reads}
}

func TestCrossPackageUsesBindingOrderAndCallResults(t *testing.T) {
	p := inspect(t, handlers, storage)
	r := p.links
	if len(r.Links) != 3 || len(r.Reads) != 1 || len(r.Issues) != 0 {
		t.Fatal(r, p.plans)
	}
	direct, helper, write := r.Links[0], r.Links[1], r.Links[2]
	for _, l := range []sqllinks.Link{direct, helper} {
		if l.Layer != "queries" || l.Name != "Label" || len(l.Inputs) != 2 || l.Inputs[0].Parameter != 3 || l.Inputs[1].Parameter != 2 ||
			l.Inputs[0].From != "v.ID" || l.Inputs[1].From != "v.Area" || l.Inputs[1].Scope != "handler" {
			t.Fatal(l)
		}
	}
	if len(direct.Calls) != 1 || len(helper.Calls) != 2 || helper.Calls[0].Results[0] != "name" || helper.Calls[1].Results[0] != "label" {
		t.Fatal(helper)
	}
	if write.Layer != "mutations" || write.Name != "Rename" || write.Inputs[0].From != "?" {
		t.Fatal(write)
	}
	read := r.Reads[0]
	if read.Binding != direct.Binding || read.Hook != direct.Hook || read.Type != "string" || read.Result != "title" || read.Error != "err" || read.CustomReceiver {
		t.Fatal(read)
	}
}

func TestUnverifiedImportsAndReceiverTypesDoNotMatch(t *testing.T) {
	for _, web := range []string{
		strings.ReplaceAll(handlers, "example.invalid/desk/", "example.invalid/other/"),
		strings.ReplaceAll(handlers, "*data.Store", "*data.Other"),
		strings.ReplaceAll(handlers, "*data.Store", "*Local"),
	} {
		if r := inspect(t, web, storage).links; len(r.Links) != 0 || len(r.Reads) != 0 {
			t.Fatal(r)
		}
	}
}

func TestAdditionalWorkNeverSelectsReadAdapter(t *testing.T) {
	for _, db := range []string{
		strings.Replace(storage, "var title string", "check(ctx);var title string", 1),
		strings.Replace(storage, "return title,err", "return title,nil", 1),
		strings.Replace(storage, ".Scan(&title)", ".Scan(other)", 1),
		strings.Replace(storage, ",id,area).Scan", ",id,id).Scan", 1),
		strings.Replace(storage, ",id,area).Scan", ",id,area+1).Scan", 1),
		strings.Replace(storage, "db *sql.DB", "db *Unknown", 1),
	} {
		r := inspect(t, handlers, db).links
		if len(r.Reads) != 0 || len(r.Links) == 0 {
			t.Fatal(r)
		}
	}
	web := strings.Replace(handlers, "title,err:=s.db", "audit();title,err:=s.db", 1)
	if r := inspect(t, web, storage).links; len(r.Reads) > 0 {
		t.Fatal("dropped preceding work")
	}
}

func TestCustomReceiverRemainsExplicit(t *testing.T) {
	db := strings.Replace(storage, "type Store struct{ db *sql.DB }", `type Wrapped struct{ *sql.DB }
func (s *Wrapped) QueryRowContext(ctx context.Context,q string,args ...any)*sql.Row{
 check(ctx)
 return s.DB.QueryRowContext(ctx,q,args...)
}
type Store struct{ db *Wrapped }`, 1)
	r := inspect(t, handlers, db).links
	if len(r.Reads) != 1 || !r.Reads[0].CustomReceiver {
		t.Fatal(r)
	}
}

func TestMutableInputsAreNotTracedThroughTheHelper(t *testing.T) {
	db := strings.Replace(storage, "var title string", "id++;var title string", 1)
	web := strings.Replace(handlers, "label,err:=s.db", "value.Area=3;label,err:=s.db", 1)
	p := inspect(t, web, db)
	if len(p.links.Reads) != 0 || len(p.links.Links) != 3 {
		t.Fatal(p.links)
	}
	inputs := p.links.Links[1].Inputs
	if inputs[0].Scope != "database" || inputs[0].From != "?" || inputs[1].Scope != "helper" || inputs[1].From != "value.Area" {
		t.Fatal(inputs)
	}
}

func TestCallingAReceiverFactoryRequiresTheOriginalHook(t *testing.T) {
	web := strings.Replace(handlers, "title,err:=s.db", "title,err:=s.selected().db", 1) + `
func(s server) selected()server{return s}
`
	if p := inspect(t, web, storage); len(p.links.Reads) != 0 {
		t.Fatal(p.links)
	}
}

func TestRepeatedStatementsAtOneLocationDoNotBorrowKeys(t *testing.T) {
	const query = `s.db.QueryRowContext(ctx,"SELECT title FROM samples WHERE id = ? AND area = ?",id,area)`
	db := strings.Replace(storage, "err:="+query, query+";err:="+query, 1)
	p := inspect(t, handlers, db)
	if len(p.links.Links) != 1 || len(p.links.Reads) != 0 || len(p.links.Issues) != 2 {
		t.Fatal(p.links)
	}
}

func TestMethodExpressionHelperKeepsArgumentOrder(t *testing.T) {
	w := strings.Replace(handlers, "s.title(r,v)", "server.title(s,r,v)", 1)
	p := inspect(t, w, storage)
	if len(p.links.Links) != 3 {
		t.Fatal(p.links)
	}
	x := p.links.Links[1].Inputs
	if x[0].From != "v.ID" || x[1].From != "v.Area" {
		t.Fatal(x)
	}
}
