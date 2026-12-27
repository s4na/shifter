package sqlargs_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/project"
	"github.com/s4na/shifter/internal/sqlargs"
	"github.com/s4na/shifter/internal/sqllinks"
)

const storage = `package inventory
import("context";"database/sql")
type Item struct{ Title string }
type Store struct{ db *sql.DB }
func (s *Store) Find(ctx context.Context,area,id int64)(Item,error){
 var item Item
 err:=s.db.QueryRowContext(ctx,"SELECT title FROM goods WHERE id = ? AND area = ?",id,area).Scan(&item.Title)
 return item,err
}`

const web = `package web
import("net/http";"fmt";"strconv";"example.invalid/store/inventory")
type server struct{ db *inventory.Store }
func preview(next http.HandlerFunc)http.HandlerFunc{
 return func(w http.ResponseWriter,r *http.Request){
  if r.Header.Get("X-Preview")!="yes"{w.WriteHeader(403);return}
  next(w,r)
 }
}
func parse(r *http.Request, key string) int64 {
 n,_:=strconv.ParseInt(r.PathValue(key),10,64)
 return n
}
func transform(v int64) int64 { return v+1 }
func (s server) show(w http.ResponseWriter,r *http.Request){
 id,err:=strconv.ParseInt(r.PathValue("slot"),10,64)
 if err!=nil{http.Error(w,"Invalid",400);return}
 item,err:=s.db.Find(r.Context(),3,id)
 if err!=nil{http.NotFound(w,r);return}
 fmt.Fprint(w,item.Title)
}
func (s server) mount(m *http.ServeMux){
 m.HandleFunc("GET /goods/{slot}/{area}",preview(s.show))
}`

func save(t *testing.T, root string, files map[string][]byte) {
	t.Helper()
	for path, data := range files {
		file := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func inspect(t *testing.T, handler, database string) *project.Project {
	t.Helper()
	root := t.TempDir()
	save(t, root, map[string][]byte{"go.mod": []byte("module example.invalid/store\n"), "web/web.go": []byte(handler), "inventory/store.go": []byte(database)})
	p, err := project.Inspect(project.Options{Direction: "to-rails", Root: filepath.Join(root, "web"), SQLRoot: filepath.Join(root, "inventory")})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Application.Endpoints) != 0 || p.Parts["path_inputs"].Converted == 0 {
		t.Fatal(p.Parts)
	}
	return p
}

func run(t *testing.T, p *project.Project, script string) {
	t.Helper()
	files, err := p.Generate(true)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	save(t, root, files)
	command := exec.CommandContext(t.Context(), "ruby", "-e", common+script)
	command.Dir = root
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
}

func TestReviewedPlanConnectsTheOriginalReadToARowReference(t *testing.T) {
	p := inspect(t, web, storage)
	links := p.Parts["sql_links"].Report.(sqllinks.Report)
	if len(links.Reads) != 0 || len(links.Links) != 1 || links.Links[0].Row == nil {
		t.Fatal(links)
	}
	row := links.Links[0].Row
	if len(row.Uses) != 1 || row.Uses[0].Column != 1 || row.Uses[0].Member != "Title" {
		t.Fatal(row)
	}
	a := p.Parts["sql_args"].Report.(sqlargs.Report)
	if len(a.Plans) != 1 || len(a.Plans[0].Slots) != 2 {
		t.Fatal(a)
	}
	slots := a.Plans[0].Slots
	if slots[0].Parameter != 3 || slots[0].Path == "" || slots[0].Inline || !slots[0].Integer || slots[1].Parameter != 2 || slots[1].Path != "" {
		t.Fatal(slots)
	}
	if _, err := sqlargs.Generate(sqlargs.Report{}); err == nil {
		t.Fatal("accepted empty report")
	}
	a.Plans = append(a.Plans, a.Plans[0])
	if _, err := sqlargs.Generate(a); err == nil {
		t.Fatal("accepted duplicate plans")
	}
	run(t, p, query)
}

func TestInlineReadInSQLOrder(t *testing.T) {
	p := inspect(t, strings.Replace(web, ",3,id)", `,parse(r,"area"),id)`, 1), storage)
	run(t, p, `
  env = request.call("+007","-03")
  state = {}
  read.call(env,state)
  env["action_dispatch.request.path_parameters"][:slot] = "1"
  abort "evaluation order" unless prepare.call(env,state) == [7,-3]
  reject.call { prepare.call(env,state,{2=>4}) }
  reject.call { prepare.call(request.call("7","3x"),state) }
  reject.call { prepare.call(request.call("7","9223372036854775808"),state) }
  ActiveRecord::Base.establish_connection(adapter:"sqlite3",database:":memory:")
  db=ActiveRecord::Base.connection
  db.execute("CREATE TABLE goods(id INTEGER,area INTEGER,title TEXT)")
  db.execute("INSERT INTO goods VALUES (7,-3,'Pine')")
  read_record=ShiftedReads.record(binding,key) do |env,state,lookup|
    lookup.call(*prepare.call(env,state))
  end
  abort "wrong record" unless read_record.call(env,state)=={"item"=>{"Title"=>"Pine"},"err"=>nil}
  abort "later hooks" unless state.fetch(key).fetch("item").fetch("Title")=="Pine"
 `)
}

func TestRejectsChangedAndUnrelatedPathValues(t *testing.T) {
	for _, test := range []struct{ name, before, argument, db string }{
		{"changed", "id = 7", "id", storage},
		{"address", "_ = &id", "id", storage},
		{"computed", "", "id+1", storage},
		{"unrelated", "_ = id", "7", storage},
		{"nested", "_ = id", "transform(parse(r,\"slot\"))", storage},
		{"in database", "", "id", strings.Replace(storage, "var item Item", "id++; var item Item", 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := strings.Replace(web, "item,err:=s.db.Find(r.Context(),3,id)", test.before+"\nitem,err:=s.db.Find(r.Context(),3,"+test.argument+")", 1)
			p := inspect(t, handler, test.db)
			if _, found := p.Parts["sql_args"]; found {
				t.Fatal(p.Parts["sql_args"])
			}
			if len(p.Parts["sql_links"].Report.(sqllinks.Report).Links) != 1 {
				t.Fatal("lost SQL link")
			}
		})
	}
}

func TestInlineSourcesMustBeAvailableAndReadInGoOrder(t *testing.T) {
	handler := strings.Replace(web, ",3,id)", ",region(r),number(r))", 1)
	handler = strings.Replace(handler, "item,err:=", "_ = id; item,err:=", 1)
	for _, names := range [][2]string{{"region", "area"}, {"number", "slot"}} {
		handler += strings.NewReplacer("HELPER", names[0], "FIELD", names[1]).Replace(`
func HELPER(r *http.Request) int64 {
 raw:=r.PathValue("extra-FIELD")
 if raw==""{raw=r.PathValue("FIELD")}
 n,_:=strconv.ParseInt(raw,10,64)
 return n
}
`)
	}
	p := inspect(t, handler, storage)
	run(t, p, `
    abort "missing resolver" if prepare
    events = []
    prepare = ShiftedArguments.prepare(binding,call,statement) do |kind, name, env, state|
      events << [kind, name]
      ""
    end
    abort "arguments" unless prepare.call(request.call("7","3"),{}) == [7,3]
    abort "source order" unless events == [["path","extra-area"],["path","extra-slot"]]
  `)
}

func TestStringParameter(t *testing.T) {
	handler := strings.Replace(web, ",3,id)", `,r.PathValue("area"),id)`, 1)
	p := inspect(t, handler, strings.Replace(storage, "area,id int64", "area string,id int64", 1))
	run(t, p, `
    env = request.call("7","005")
    state = {}
    read.call(env,state)
    abort "unexpected conversion" unless prepare.call(env,state) == [7,"005"]
  `)
}
