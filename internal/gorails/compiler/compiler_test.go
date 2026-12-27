package compiler

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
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
 Ref = Struct.new(:read, :write, :type)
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
	cmd := exec.Command("ruby", "--disable-gems", "-")
	cmd.Dir = t.TempDir()
	cmd.Stdin = strings.NewReader(code + runner)
	out, err := cmd.CombinedOutput()
	if err != nil || string(out) != message {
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
	if err != nil || !strings.Contains(code, `"QueryContext"`) || !strings.Contains(code, "*v") {
		t.Fatalf("expected a statement with bind parameters: %v %s", err, code)
	}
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
