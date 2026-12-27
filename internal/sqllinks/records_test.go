package sqllinks_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	generator "github.com/s4na/shifter/internal/project"
	"github.com/s4na/shifter/internal/sqllinks"
)

const recordsDB = `package inventory
import("context";"database/sql";"errors")
type Account struct{ db *connection }
type connection struct{ *sql.DB }
type Item struct{ Category string; Level int; Label string }
type unit struct{ field *int }
func (u unit) Scan(raw any)error{
 n,ok:=raw.(int64)
 if !ok||n<0{return errors.New("bad level")}
 *u.field=int(n)+1
 return nil
}
func (s *Account) Find(ctx context.Context,area,id int64)(Item,error){
 return read(s.db.QueryRowContext(ctx,"SELECT label,level,category FROM goods WHERE id = ? AND area = ?",id,area))
}
func read(row *sql.Row)(Item,error){
 var item Item
 err:=row.Scan(&item.Label,unit{&item.Level},&item.Category)
 return item,err
}`

const recordsWeb = `package web
import("net/http";"example.invalid/desk/inventory";"strconv";"fmt")
type site struct { db *inventory.Account }
func gate(next func(http.ResponseWriter,*http.Request,int64))http.HandlerFunc{
 return func(w http.ResponseWriter,r *http.Request){
  if r.Header.Get("X-Preview")!="yes"{w.WriteHeader(403);return}
  next(w,r,3)
 }
}
func (s site) fail(w http.ResponseWriter,err error){
 http.Error(w,"Missing",404)
}
func (s site) show(w http.ResponseWriter,r *http.Request,area int64){
 item,err:=s.db.Find(r.Context(),area,number(r,"id"))
 if err!=nil{s.fail(w,err);return}
 fmt.Fprint(w,item.Label,item.Level,item.Category)
}
func number(r *http.Request,key string)int64{
 n,_:=strconv.ParseInt(r.PathValue(key),10,64)
 return n
}
func (s site) mount(m *http.ServeMux){
 m.HandleFunc("GET /goods/{id}",gate(s.show))
}`

func recordsProject(t *testing.T, web, db string) (*generator.Project, sqllinks.Report) {
	t.Helper()
	root := t.TempDir()
	put(t, root, "go.mod", []byte("module example.invalid/desk\n"))
	put(t, root, "inventory/storage.go", []byte(db))
	put(t, root, "web/web.go", []byte(web))
	p, err := generator.Inspect(generator.Options{Direction: "to-rails", Root: filepath.Join(root, "web"), SQLRoot: filepath.Join(root, "inventory")})
	if err != nil {
		t.Fatal(err)
	}
	r, ok := p.Parts["sql_links"].Report.(sqllinks.Report)
	if !ok || len(r.Links) != 1 || len(p.Application.Endpoints) != 0 || len(r.Reads) != 0 {
		t.Fatal(p.Parts)
	}
	return p, r
}

func TestRecordRequiresAnExactStandaloneRead(t *testing.T) {
	for _, web := range []string{
		strings.Replace(recordsWeb, "area,number", "transform(area),number", 1),
		strings.Replace(recordsWeb, "number(r,\"id\")", "derive(r)", 1),
		strings.Replace(recordsWeb, "r.Context()", "other()", 1),
		strings.Replace(recordsWeb, "fmt.Fprint", "item.Label=\"fixed\";fmt.Fprint", 1),
		strings.Replace(recordsWeb, "item,err:=", "verify();item,err:=", 1),
	} {
		if _, r := recordsProject(t, web, recordsDB); len(r.Records) > 0 {
			t.Fatal(r)
		}
	}
	for _, db := range []string{
		strings.Replace(recordsDB, "unit{&item.Level}", "convert(&item.Level)", 1),
		strings.Replace(recordsDB, "&item.Category", "&item.Label", 1),
		strings.Replace(recordsDB, "var item", "audit();var item", 1),
		strings.Replace(recordsDB, "return item,err", "return item,nil", 1),
		strings.Replace(recordsDB, ",id,area)", ",area,area)", 1),
	} {
		if _, r := recordsProject(t, recordsWeb, db); len(r.Records) > 0 {
			t.Fatal(r)
		}
	}
}

func TestRecordRequiresAReviewedReceiverAndAllScanners(t *testing.T) {
	p, r := recordsProject(t, recordsWeb, recordsDB)
	if len(r.Records) != 1 || p.Parts["sql_links"].Converted != 1 || p.Parts["sql_args"].Converted != 1 {
		t.Fatal(r)
	}
	read := r.Records[0]
	if !read.CustomReceiver || len(read.Columns) != 3 || read.Columns[1].Kind != "custom" || read.Columns[1].Field != "Level" || read.Type != "record" {
		t.Fatal(read)
	}
	if _, err := sqllinks.Generate(sqllinks.Report{Reads: r.Records, Records: r.Records}); err == nil {
		t.Fatal("accepted duplicate keys")
	}
	files, err := p.Generate(true)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for path, data := range files {
		put(t, dir, path, data)
	}
	cmd := exec.CommandContext(t.Context(), "ruby", "-e", recordTest)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "RAILS_ENV=test")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
}
