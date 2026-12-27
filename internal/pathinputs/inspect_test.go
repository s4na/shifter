package pathinputs_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/pathinputs"
	"github.com/s4na/shifter/internal/responses"
	"github.com/s4na/shifter/internal/routes/gohandler"
	"github.com/s4na/shifter/internal/routes/discovery"
)

const base = `package web
import (
 h "net/http"
 n "strconv"
)
func install(m *h.ServeMux) {
 m.HandleFunc("GET /box/{slot}", show)
}
func small(req *h.Request, field string)int64{
 x,_:= n.ParseInt(req.PathValue(field),10,64)
 return x
}
func choose(req *h.Request)int64{
 x:=req.PathValue("room")
 if x=="" {x=req.Form.Get("index")}
 if x=="" {x=req.PathValue("slot")}
 id,_:= n.ParseInt(x,10,64)
 return id
}
func show(w h.ResponseWriter, req *h.Request){
 // actions
}
`

func fixture(t *testing.T, source string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "web.go"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	return root
}

func inspect(t *testing.T, src, body string) pathinputs.Report {
	t.Helper()
	root := fixture(t, strings.Replace(src, "// actions", body, 1))
	pkg, err := gohandler.Read(root)
	if err != nil {
		t.Fatal(err)
	}
	r, err := discovery.Go(root)
	if err != nil {
		t.Fatal(err)
	}
	f := flows.Inspect(pkg, r.Routes, responses.Inspect(pkg))
	if len(f.Flows) != len(r.Routes) || len(f.Flows) == 0 {
		t.Fatal(r, f)
	}
	return pathinputs.Inspect(pkg, f.Flows)
}

func TestOnlyStandaloneAssignmentsCanReplaceHooks(t *testing.T) {
	r := inspect(t, base, `
 if raw:=req.PathValue("slot"); raw=="" { w.WriteHeader(400);return }
 id,err:=n.ParseInt(req.PathValue("slot"),10,64)
 if err!=nil { w.WriteHeader(422);return }
 if err:=update(small(req,"slot"));err!=nil { fail(w);return }
 check()
 name,err:=lookup(choose(req))
 if err!=nil{fail(w);return}
 output(w,id,name)
 `)
	if len(r.Inputs) != 4 || len(r.Issues) > 0 {
		t.Fatal(r)
	}
	raw, num, small, choose := r.Inputs[0], r.Inputs[1], r.Inputs[2], r.Inputs[3]
	if !raw.Ready || raw.Integer || raw.Value != "raw" || raw.Error != "" || raw.Binding[1] != "/box/:slot" {
		t.Fatal(raw)
	}
	if !num.Ready || !num.Integer || num.Value != "id" || num.Error != "err" || num.Hook == num.Key {
		t.Fatal(num)
	}
	if small.Ready || small.Helper == "" || !small.Integer || small.Value != "" || small.Sources[0] != (pathinputs.Source{Kind: "capture", Name: "slot"}) {
		t.Fatal(small)
	}
	want := []pathinputs.Source{{Kind: "path", Name: "room"}, {Kind: "form", Name: "index"}, {Kind: "capture", Name: "slot"}}
	if choose.Ready || choose.Helper == "" || choose.Helper == small.Helper || len(choose.Sources) != len(want) {
		t.Fatal(choose)
	}
	for i, x := range want {
		if choose.Sources[i] != x {
			t.Fatal(choose)
		}
	}
}

func TestNoBorrowingBetweenDifferentRoutes(t *testing.T) {
	src := strings.Replace(base, "m.HandleFunc", `m.HandleFunc("GET /bin/{area}", show)
 m.HandleFunc`, 1)
	r := inspect(t, src, `if raw:=req.PathValue("slot");raw==""{w.WriteHeader(400);return}
 finish(w)`)
	if len(r.Inputs) != 1 || len(r.Issues) != 1 || r.Inputs[0].Binding[1] != "/box/:slot" || r.Issues[0].Binding[1] != "/bin/:area" {
		t.Fatal(r)
	}
}

func TestUnverifiedCallsRemainManual(t *testing.T) {
	for label, read := range map[string]string{
		"computed": "req.PathValue(key())",
		"other":    "another.PathValue(\"slot\")",
		"missing":  "req.PathValue(\"other\")",
		"shadow":   "funcs.PathValue(\"slot\")",
		"indirect": "small(other,\"slot\")",
		"unnamed":  "small(req,getName())",
	} {
		t.Run(label, func(t *testing.T) {
			r := inspect(t, base, "if req.Method==\"HEAD\"{w.WriteHeader(204);return}; output(w,"+read+")")
			if len(r.Inputs) > 0 {
				t.Fatal(r)
			}
		})
	}
	for _, stmt := range []string{`req.SetPathValue("slot","4")`, `(*h.Request).SetPathValue(req,"slot","4")`, `req=other`, `*req=*other`, `change(&req)`} {
		r := inspect(t, base, stmt+`; if raw:=req.PathValue("slot");raw==""{fail(w);return};finish(w)`)
		if len(r.Inputs) != 0 || len(r.Issues) != 1 {
			t.Fatal(r)
		}
	}
}

func TestDoNotFoldWorkIntoAnInput(t *testing.T) {
	for _, change := range [][2]string{
		{"x:=", "audit(req);x:="},
		{"x==", "x!="},
		{"req.Form.Get", "req.Header.Get"},
		{"req.Form.Get", "other.Form.Get"},
		{"return id", "return id+1"},
		{",10,64", ",16,64"},
		{",10,64", ",10,32"},
		{"id,_:=", "id,err:="},
		{"n \"strconv\"", "n \"example.invalid/strconv\""},
	} {
		src := strings.ReplaceAll(base, change[0], change[1])
		r := inspect(t, src, `if err:=check(choose(req));err!=nil{fail(w);return}; finish(w)`)
		if len(r.Inputs) != 0 {
			t.Fatal(change, r)
		}
	}
	for _, body := range []string{
		`audit();id,err:=n.ParseInt(req.PathValue("slot"),10,64)`,
		`var id int64;var err error;id,err=n.ParseInt(req.PathValue("slot"),10,64)`,
		`id,err:=n.ParseInt(req.PathValue("slot"),16,64)`,
		`id,err:=read(req.PathValue("slot"))`,
	} {
		r := inspect(t, base, body+`; if err!=nil{fail(w);return}; finish(w,id)`)
		if len(r.Inputs) != 1 || r.Inputs[0].Ready {
			t.Fatal(body, r)
		}
	}
}
