package goinput

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/routes/discovery"
)

func goEndpoints(t *testing.T, root string) endpoint.Report {
	t.Helper()
	rs, err := discovery.Go(root)
	if err != nil || len(rs.Issues) != 0 {
		t.Fatalf("routes: %+v, %v", rs.Issues, err)
	}
	qs, err := queries.Go(root)
	if err != nil || len(qs.Issues) != 0 {
		t.Fatalf("queries: %+v, %v", qs.Issues, err)
	}
	report, err := readHandlers(root, rs.Routes, qs.Queries)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func goTestApp(t *testing.T, source string) endpoint.Report {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "app.go"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	return goEndpoints(t, root)
}

func demoGoSource(t *testing.T) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "demo", "go", "app.go"))
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}

func TestGoReads(t *testing.T) {
	got := goEndpoints(t, filepath.Join("..", "..", "..", "demo", "go"))
	if len(got.Issues) != 0 || len(got.Endpoints) != 2 {
		t.Fatalf("report = %+v", got)
	}
	list, one := got.Endpoints[0], got.Endpoints[1]
	if list.Kind != "list" || !slices.Equal(list.Args, []endpoint.Param{{Name: "hall", Kind: "string"}}) || list.SQL != "SELECT id, hall, watts FROM lamps WHERE hall = ? ORDER BY id" {
		t.Fatalf("list = %+v", list)
	}
	if one.Kind != "one" || !slices.Equal(one.Args, []endpoint.Param{{Name: "id", Kind: "string"}}) || one.SQL != "SELECT id, hall, watts FROM lamps WHERE id = ?" || one.MissingStatus != 404 || !reflect.DeepEqual(one.Missing, map[string]any{"error": "missing"}) {
		t.Fatalf("one = %+v", one)
	}
	for _, ep := range got.Endpoints {
		if ep.Status != 200 || ep.ContentType != "application/json" || !slices.Equal(ep.Fields, []endpoint.Field{{Name: "id", Kind: "integer"}, {Name: "hall", Kind: "string"}, {Name: "watts", Kind: "integer", Nullable: true}}) ||
			ep.FailureStatus != 500 || !reflect.DeepEqual(ep.Failure, map[string]any{"error": "read failed"}) {
			t.Errorf("read = %+v", ep)
		}
	}
}

func TestGoScanOrderAndBindings(t *testing.T) {
	src := strings.NewReplacer("Lamp", "Meter", "lamp", "meter", "writeJSON", "respond", "writeList", "collect",
		"api", "receiver", "json:\"hall\"", "json:\"room\"", "&lamp.ID, &lamp.Hall", "&meter.Hall, &meter.ID",
		"SELECT id, hall", "SELECT hall, id", "http.StatusNotFound", "410", "missing", "gone").Replace(demoGoSource(t))
	got := goTestApp(t, src)
	if len(got.Issues) != 0 || len(got.Endpoints) != 2 {
		t.Fatalf("report = %+v", got)
	}
	for _, ep := range got.Endpoints {
		if !slices.Equal(ep.Fields, []endpoint.Field{{Name: "room", Kind: "string"}, {Name: "id", Kind: "integer"}, {Name: "watts", Kind: "integer", Nullable: true}}) {
			t.Errorf("fields = %+v", ep.Fields)
		}
	}
	if one := got.Endpoints[1]; one.MissingStatus != 410 || !reflect.DeepEqual(one.Missing, map[string]any{"error": "gone"}) {
		t.Errorf("missing = %+v", one)
	}
}

func TestGoHandlerResponses(t *testing.T) {
	got := goTestApp(t, `
package sample
import (
    httpx "net/http"
    j "encoding/json"
    "fmt"
    "io"
)
const label = "blue"
func main(){
    httpx.Handle("POST /status",httpx.HandlerFunc(status))
    httpx.HandleFunc("GET /text",func(w httpx.ResponseWriter,_ *httpx.Request) {w.Write([]byte("ok"))})
    httpx.HandleFunc("DELETE /item/{id}",empty)
    httpx.HandleFunc("GET /version",version)
    httpx.HandleFunc("GET /line",line)
    httpx.HandleFunc("GET /data",data)
    httpx.ListenAndServe(":8080",nil)
}
func status(out httpx.ResponseWriter, r *httpx.Request) {
    out.Header().Set("Content-Type","application/json; charset=utf-8")
    out.WriteHeader(httpx.StatusCreated)
    j.NewEncoder(out).Encode(map[string]any{"label":label,"flags":[]any{true,2,nil}})
}
func empty(w httpx.ResponseWriter, _ *httpx.Request) { w.WriteHeader(204) }
func version(w httpx.ResponseWriter, _ *httpx.Request) {io.WriteString(w,"v1")}
func line(w httpx.ResponseWriter, _ *httpx.Request) {fmt.Fprintln(w,"ready")}
func data(w httpx.ResponseWriter, _ *httpx.Request) {j.NewEncoder(w).Encode([]string{"hello"})}
`)
	if len(got.Issues) != 0 || len(got.Endpoints) != 6 {
		t.Fatalf("report = %+v", got)
	}
	for i, want := range []endpoint.Spec{
		{Kind: "json", Status: 201, ContentType: "application/json; charset=utf-8", Body: map[string]any{"label": "blue", "flags": []any{true, int64(2), nil}}},
		{Kind: "text", Status: 200, ContentType: "text/plain; charset=utf-8", Body: "ok"},
		{Kind: "empty", Status: 204},
		{Kind: "text", Status: 200, ContentType: "text/plain; charset=utf-8", Body: "v1"},
		{Kind: "text", Status: 200, ContentType: "text/plain; charset=utf-8", Body: "ready\n"},
		{Kind: "json", Status: 200, ContentType: "text/plain; charset=utf-8", Body: []any{"hello"}},
	} {
		ep := got.Endpoints[i]
		want.Route = ep.Route
		if !reflect.DeepEqual(ep, want) {
			t.Errorf("handler %d = %+v, want %+v", i, ep, want)
		}
	}
}

func TestGoRejectsUntranslatedReadBehavior(t *testing.T) {
	src := demoGoSource(t)
	for _, tc := range []struct {
		name, old, next string
		unsupported     int
	}{
		{"authorization", "var lamp Lamp", "if !allowed(r) { return }; var lamp Lamp", 1},
		{"middleware", "return mux", "return protect(mux)", 2},
		{"wrapped handler", "api.show)", "verify(api.show))", 1},
		{"unknown path key", `r.PathValue("id")`, `r.PathValue("other")`, 1},
		{"query argument function", `r.PathValue("id")`, `parseID(r.PathValue("id"))`, 1},
		{"custom driver", "DB *sql.DB", "DB *OtherDB", 2},
		{"different scan source", "&lamp.Watts", "&other.Watts", 1},
		{"duplicate scan destination", "&lamp.Watts", "&lamp.ID", 1},
		{"partial scan", ", &lamp.Watts", "", 1},
		{"ignored iteration error", "rows.Err()", "nil", 1},
		{"extra loop statement", "items = append", "audit(); items = append", 1},
		{"ignored query error", "writeList(w, rows, err)", "writeList(w, rows, nil)", 1},
		{"dynamic output", "Encode(value)", "Encode(transform(value))", 2},
		{"error guard", "if errors.Is", "if audit(); errors.Is", 2},
		{"omit field", `json:"watts"`, `json:"watts,omitempty"`, 2},
		{"duplicate key", `json:"watts"`, `json:"id"`, 2},
		{"custom encoding", "type API", "func (Lamp) MarshalJSON() ([]byte,error) {return nil,nil}; type API", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := strings.Replace(src, tc.old, tc.next, 1)
			if src == source {
				t.Fatal("fixture was not changed")
			}
			got := goTestApp(t, source)
			if len(got.Issues) != tc.unsupported || len(got.Endpoints) != 2-tc.unsupported {
				t.Fatalf("report = %+v", got)
			}
		})
	}
}

func TestGoRejectsUntranslatedResponseBehavior(t *testing.T) {
	for name, body := range map[string]string{
		"additional header":      `w.Header().Set("Set-Cookie","token")`,
		"late header":            `w.WriteHeader(200);w.Header().Set("Content-Type","application/json")`,
		"authorization":          `if !allowed(r){return}; w.WriteHeader(204)`,
		"unknown writer":         `other.Write([]byte("ok"))`,
		"dynamic response":       `json.NewEncoder(w).Encode(r.PathValue("key"))`,
		"base64":                 `json.NewEncoder(w).Encode([]byte{1,2})`,
		"custom Stringer":        `fmt.Fprint(w,Message("hello"))`,
		"custom JSON":            `json.NewEncoder(w).Encode(Message("hello"))`,
		"ignored initialization": `_ = audit(); w.WriteHeader(200)`,
		"multiple responses":     `w.WriteHeader(200);w.WriteHeader(204)`,
	} {
		t.Run(name, func(t *testing.T) {
			got := goTestApp(t, `package sample
import ("net/http";"encoding/json";"fmt")
type Message string
func (m Message) String() string { return "other" }
func (m Message) MarshalJSON() ([]byte,error){ return nil,nil }
func handler(w http.ResponseWriter,r *http.Request){ `+body+` }
func register(){http.HandleFunc("GET /ping",handler)}
`)
			if len(got.Endpoints) != 0 || len(got.Issues) != 1 {
				t.Fatalf("report = %+v", got)
			}
		})
	}
}

func TestGoResponseHelperAndInlineRead(t *testing.T) {
	const source = `package sample
import (
    "database/sql"
    "encoding/json"
    "log"
    "net/http"
)
var db *sql.DB
type Item struct {
    Active bool
    Weight *float64
}
func main(){
    mux:=http.NewServeMux()
    mux.HandleFunc("GET /items/{zone}/{id}", show)
    mux.HandleFunc("GET /health", health)
    log.Fatal(http.ListenAndServe(":8000",mux))
}
func respond(w http.ResponseWriter, code int, value interface{}) {
    w.Header().Set("Content-Type","application/json")
    w.WriteHeader(code)
    json.NewEncoder(w).Encode(value)
}
func health(w http.ResponseWriter, r *http.Request) {
    respond(w,http.StatusOK,map[string]any{"up":true,"average":1.2})
}
func show(w http.ResponseWriter, r *http.Request) {
    var item Item
    err:=db.QueryRow("SELECT active, weight FROM items WHERE id = ? AND zone = ?",r.PathValue("id"),r.PathValue("zone")).Scan(&item.Active,&item.Weight)
    if err==sql.ErrNoRows {
        respond(w,http.StatusNotFound,map[string]string{"message":"missing"})
        return
    }
    if err!=nil {
        respond(w,http.StatusServiceUnavailable,map[string]string{"message":"busy"})
        return
    }
    respond(w,http.StatusOK,item)
}
`
	report := goTestApp(t, source)
	if len(report.Issues) != 0 || len(report.Endpoints) != 2 {
		t.Fatalf("report = %+v", report)
	}
	ep := report.Endpoints[0]
	if ep.Kind != "one" || ep.Status != 200 || ep.MissingStatus != 404 || ep.FailureStatus != 503 || ep.ContentType != "application/json" ||
		!reflect.DeepEqual(ep.Failure, map[string]any{"message": "busy"}) ||
		!slices.Equal(ep.Args, []endpoint.Param{{Name: "id", Kind: "string"}, {Name: "zone", Kind: "string"}}) ||
		!slices.Equal(ep.Fields, []endpoint.Field{{Name: "Active", Kind: "boolean"}, {Name: "Weight", Kind: "float", Nullable: true}}) {
		t.Errorf("read = %+v", ep)
	}
	if ep := report.Endpoints[1]; ep.Kind != "json" || ep.Status != 200 || !reflect.DeepEqual(ep.Body, map[string]any{"up": true, "average": 1.2}) {
		t.Errorf("json = %+v", ep)
	}
	for _, tc := range []struct {
		name, old, sub string
		count          int
	}{
		{"extra effect", "w.WriteHeader(code)", "track(); w.WriteHeader(code)", 2},
		{"wrong status", "w.WriteHeader(code)", "w.WriteHeader(200)", 2},
		{"wrapper", ":8000\",mux", ":8000\",protect(mux)", 2},
		{"no return", "return", "", 1},
		{"wrong content", "respond(w,http.StatusOK,item)", "json.NewEncoder(w).Encode(item)", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := goTestApp(t, strings.Replace(source, tc.old, tc.sub, 1))
			if len(got.Issues) != tc.count || len(got.Endpoints) != 2-tc.count {
				t.Fatalf("report = %+v", got)
			}
		})
	}
}

func TestGoInlineList(t *testing.T) {
	const source = `package sample
import ("database/sql"; "encoding/json"; "net/http")
type Row struct { Code string }
var db *sql.DB
func register(){http.HandleFunc("GET /rows",list)}
func send(w http.ResponseWriter,status int,body any) {
    w.Header().Set("Content-Type","application/json")
    w.WriteHeader(status)
    json.NewEncoder(w).Encode(body)
}
func list(w http.ResponseWriter,r *http.Request) {
    rows, err := db.Query("SELECT code FROM rows")
    if err != nil {send(w,500,"failed");return}
    defer rows.Close()
    items := make([]Row,0)
    for rows.Next() {
        item:=Row{}
        if err:=rows.Scan(&item.Code);err!=nil {send(w,500,"failed");return}
        items=append(items,item)
    }
    if err:=rows.Err();err!=nil {send(w,500,"failed");return}
    send(w,200,items)
}
`
	got := goTestApp(t, source)
	if len(got.Issues) != 0 || len(got.Endpoints) != 1 {
		t.Fatalf("report = %+v", got)
	}
	ep := got.Endpoints[0]
	if ep.Kind != "list" || ep.FailureStatus != 500 || ep.Failure != "failed" || !slices.Equal(ep.Fields, []endpoint.Field{{Name: "Code", Kind: "string"}}) {
		t.Errorf("list = %+v", ep)
	}
	for old, next := range map[string]string{
		`500,"failed"`:  `503,"offline"`,
		`make([]Row,0)`: `make([]Row,1)`,
		`rows.Err()`:    `other.Err()`,
	} {
		got := goTestApp(t, strings.Replace(source, old, next, 1))
		if len(got.Issues) != 1 || len(got.Endpoints) != 0 {
			t.Errorf("with %s: %+v", next, got)
		}
	}
}

func TestGoRejectsDefaultMuxWrapper(t *testing.T) {
	got := goTestApp(t, `package sample
import "net/http"
func init(){http.HandleFunc("GET /private",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)})}
func main(){http.ListenAndServe(":8000",protect(http.DefaultServeMux))}
`)
	if len(got.Endpoints) != 0 || len(got.Issues) != 1 {
		t.Fatalf("report = %+v", got)
	}
}
