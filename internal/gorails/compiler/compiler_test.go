package compiler

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/gorails/program"
	"github.com/s4na/shifter/internal/gorails/values"
	"github.com/s4na/shifter/internal/gorails/web"
)

// Only execute output derived from this test's in-memory synthetic fixture.
// Exercise lambdas directly so no Rails host, database, or server is needed.
func TestLambdaEvaluation(t *testing.T) {
	const message = "ink #{raise 'escaped'} #$ruby #@field \n \"雪\" \\"
	source := `package main
import web "net/http"
func setup() *web.ServeMux {
 mux:=web.NewServeMux()
 mux.HandleFunc("GET /ink", func(w web.ResponseWriter,r *web.Request) {
  exercise(1, func(x int){}, func(q *int){})
 })
 return mux
}
func exercise(n int, save func(int), edit func(*int)) (int,int,int,string) {
 defer save(n)
 a,b:=n,n+1
 if n:=n+4; n>0 {
  defer save(n)
  n++
 }
 a,b=b,a
 read:=func(x int) int {return a+x}
 edit(&a)
 return read(n),b,n,` + strconv.Quote(message) + `
}
func disconnected(){go disconnected()}
`
	code, err := Compile(map[string]string{"ink.go": source})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(code, "disconnected") || strings.Contains(code, "#{") {
		t.Fatal("unreachable code or interpolation in output")
	}
	runner := `
class ShiftedProgram
 def register(owner, name, body)
  @sample=body if owner.empty? && name=="exercise"
 end
 def run
  initialize_types
  seen=[]
  edit=->(q) { q.write.call(q.read.call+8) }
  result=@sample.call(2, ->(n){ seen<<n }, edit)
  raise unless seen==[6,2] && result[0..2]==[13,2,2]
  print result.last
 end
end
ShiftedProgram.new.run
`
	runSynthetic(t, code, runner, message)
}

func runSynthetic(t *testing.T, code, runner, want string) {
	t.Helper()
	cmd := exec.Command("ruby", "-")
	cmd.Dir = t.TempDir()
	cmd.Stdin = strings.NewReader(string(values.Files()["values.rb"]) + "\n" + string(program.Files()["functions.rb"]) + "\n" + code + runner)
	out, err := cmd.Output()
	if fail, ok := err.(*exec.ExitError); ok {
		t.Fatalf("Ruby failed: %s", fail.Stderr)
	}
	if err != nil || string(out) != want {
		t.Fatalf("unexpected evaluation: %v %s\n%s", err, out, code)
	}
}

func TestTypedReferencesAndSelectors(t *testing.T) {
	code, err := Compile(map[string]string{
		"a.go": `package main
import ("encoding/json"; "net/http")
func attach() *http.ServeMux{
 h:=http.NewServeMux()
 h.HandleFunc("GET /shape", func(w http.ResponseWriter,r *http.Request){
  x:=optional()
  x.tap()
  var fields map[string]json.RawMessage
  json.Unmarshal(nil,&fields)
  v,ok:=fields["x"]
  if ok {w.Write(v)}
 })
 return h
}`,
		"b.go": `package main
type Node struct { Count int }
func optional()*Node{return nil}
func (n *Node) tap(){ if n!=nil{n.Count++} }
`})
	if err != nil {
		t.Fatal(err)
	}
	for _, str := range []string{`typed_call("Node",`, `register("Node", "tap"`, `Ref.new(`, `, "map[string]json.RawMessage")`, `index_pair(`} {
		if !strings.Contains(code, str) {
			t.Fatalf("missing %s\n%s", str, code)
		}
	}
}

func TestListenerEntry(t *testing.T) {
	code, err := Compile(map[string]string{"local.go": `package main
import ("log";"net/http")
func main(){
 http.HandleFunc("POST /ink",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(http.StatusNoContent)})
 log.Fatal(http.ListenAndServe(":8080",nil))
}`})
	if err != nil || !strings.Contains(code, `register("", "main"`) {
		t.Fatalf("bad main: %v %s", err, code)
	}
}

func TestRejectWithoutPartialProgram(t *testing.T) {
	for _, snippet := range []string{
		`go fetch()`, `select {}`, `var ch chan int`, `invalid()`, `http.Get("https://example.test")`, `log.Fatal("stop")`,
		`db.Exec(r.PathValue("x"))`, `db.QueryRowContext(r.Context(),"SELECT "+r.Host)`, `db.Query("SELECT "+strings.Repeat(r.Host, 2))`,
		`query:=db.Query; query(r.Host)`, `var sql="SELECT 1"; db.Query(sql)`,
	} {
		source := `package main
import("net/http";"strings";"database/sql";"log")
func mount(db *sql.DB){
 http.HandleFunc("GET /ink",func(w http.ResponseWriter,r *http.Request){` + snippet + `})
}`
		code, err := Compile(map[string]string{"private.go": source})
		if err == nil || code != "" || strings.Contains(err.Error(), "private.go") {
			t.Errorf("rejection failed for %q: %q %v", snippet, code, err)
		}
	}
}

func TestFixedStatementAndPlaceholderCount(t *testing.T) {
	code, err := Compile(map[string]string{"ink.go": `package main
import ("net/http";"strings";"database/sql")
const prefix="SELECT shade FROM paints WHERE code IN (?"
func mount(db *sql.DB){
 http.HandleFunc("GET /ink",func(w http.ResponseWriter,r *http.Request){
 args:=[]any{1,2,3}
 const end=")"
 db.QueryContext(r.Context(),prefix+strings.Repeat(",?",len(args)-1)+end,args...)
 })
}`})
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the generated route and observe the adapter boundary without
	// opening a database or depending on generated Ruby variable names.
	support := string(program.Files()["dispatch.rb"]) + "\n" + string(web.Files()["lib/rack.rb"]) +
		"\n" + string(web.Files()["lib/http.rb"]) + "\n"
	runSynthetic(t, support+code, `
class ShiftedProgram
  def external_call(receiver, name, args)
    @calls << [receiver, name, args]
    [nil, nil]
  end

  def verify
    @calls = []
    db = Object.new
    global("mount").call(db)
    request = from_rack("REQUEST_METHOD" => "GET", "PATH_INFO" => "/ink")
    @default_mux.fetch(["GET", "/ink"]).call(nil, request)
    sql = "SELECT shade FROM paints WHERE code IN (?,?,?)"
    raise unless @calls == [[db, "QueryContext", [request.context, sql, 1, 2, 3]]]
    print "ok"
  end
end
ShiftedProgram.new.verify
`, "ok")
}

func TestRejectCustomConversionsForReferencedTypes(t *testing.T) {
	for _, method := range []string{
		"MarshalJSON() ([]byte,error) {return nil,nil}",
		"UnmarshalJSON(data []byte) error {return nil}",
		"MarshalText() ([]byte,error) {return nil,nil}",
		"UnmarshalText(data []byte) error {return nil}",
		"Scan(v any) error {return nil}",
		"Value() (driver.Value,error) {return nil,nil}",
	} {
		for _, receiver := range []string{"Note", "*Note"} {
			source := `package main
import ("encoding/json";"database/sql/driver";"net/http")
type Note struct { Colour string }
func (n ` + receiver + `) ` + method + `
type Wrapper struct { Payload []Note }
func mount() {
 http.HandleFunc("GET /ink",func(w http.ResponseWriter,r *http.Request){
  json.NewEncoder(w).Encode(Wrapper{})
 })
}
`
			got, err := Compile(map[string]string{"note.go": source})
			if err == nil || got != "" || !strings.Contains(err.Error(), "custom JSON") {
				t.Fatalf("accepted converter %s.%s: %v", receiver, method, err)
			}
		}
	}
}

func TestImportIdentity(t *testing.T) {
	for _, path := range []string{"http", "example.test/net/http", "example.test/shadow"} {
		source := `package main
import http "` + path + `"
func mount() { http.HandleFunc("GET /ink", nil) }
`
		got, err := Compile(map[string]string{"mount.go": source})
		if err == nil || got != "" {
			t.Fatalf("treated %q as a standard library import", path)
		}
	}
}

func TestIntegerWidths(t *testing.T) {
	code, err := Compile(map[string]string{"scale.go": `package main
import "net/http"
type Mark uint8
func setup(){
 http.HandleFunc("GET /scale",func(w http.ResponseWriter,r *http.Request){
  scale(0,0,0,0)
 })
}
func scale(max int, narrow int8, u Mark, wide uint64) (int,int8,int8,Mark,Mark,int8,int8,Mark,bool,uint64,uint64,uint16){
 a:=narrow
 a++
 b:=u
 b+=1
 c:=u
 c<<=1
 d:=narrow
 d*=2
 tail:=uint16(0)
 tail--
 return max+1,a,-a,b,c,d,a / -1,^u,1+narrow<0,wide+1,(1<<63)/2,tail
}
`})
	if err != nil {
		t.Fatal(err)
	}
	runSynthetic(t, code, `
class ShiftedProgram
 def register(owner, name, body)
  @sample=body if owner.empty? && name=="scale"
 end
 def run
  initialize_types
  values=@sample.call(2**63-1,127,255,2**64-1)
  print values.join(",")
 end
end
ShiftedProgram.new.run
`, "-9223372036854775808,-128,-128,0,254,-2,-128,0,true,0,4611686018427387904,65535")
}

func TestHandlerForwarding(t *testing.T) {
	code, err := Compile(map[string]string{"pass.go": `package main
import "net/http"
func mount(next http.Handler){
 http.HandleFunc("GET /preview",func(w http.ResponseWriter,r *http.Request){next.ServeHTTP(w,r)})
}`})
	if err != nil || !strings.Contains(code, `call(v1, "ServeHTTP",`) {
		t.Fatalf("unexpected forwarding: %v %s", err, code)
	}
}

func TestDeferredValueAndPointerArguments(t *testing.T) {
	code, err := Compile(map[string]string{"sample.go": `package main
import "net/http"
type Item struct { N int }
func routes() *http.ServeMux {
 m:=http.NewServeMux()
 m.HandleFunc("GET /items",func(w http.ResponseWriter,r *http.Request){exercise(func(Item,*Item){})})
 return m
}
func exercise(save func(Item,*Item)) {
 v:=Item{N:1}
 defer save(v,&v)
 v.N=9
}`})
	if err != nil {
		t.Fatal(err)
	}
	runSynthetic(t, code, `
class ShiftedProgram
 def register(owner, name, body)
  @exercise=body if name=="exercise"
 end
 def put(o,k,v)
  write_field(deref(o),k,v)
 end
 def run
  initialize_types
  @exercise.call(->(value,ref) {print value.fields.fetch("N"),":",deref(ref).fields.fetch("N")})
 end
end
ShiftedProgram.new.run
`, "1:9")
}
