package responses

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStatusAndTypeBeforeTerminalWrite(t *testing.T) {
	dir := fixture(t, `package api
import (
    web "net/http"
    "fmt"
)
func install(m *web.ServeMux) {
  m.HandleFunc(web.MethodGet+" /clay", func(w web.ResponseWriter, r *web.Request) {
    w.Header().Set("Content-Type","text/plain")
    if r.Header.Get("X-Draft") != "" {
      w.Header().Set("Content-Type", "text/csv")
      w.WriteHeader(web.StatusCreated)
      w.Write([]byte("a,b"))
      return
    }
    fmt.Fprintln(w, "later")
  })
}`)
	r, err := Go(dir)
	if err != nil || len(r.Issues) > 0 || len(r.Responses) != 2 {
		t.Fatalf("%v %+v", err, r)
	}
	got := map[int]Response{}
	for _, v := range r.Responses {
		got[v.Status] = v
		if len(v.Bindings) != 1 || v.Bindings[0].Pattern != "GET /clay" || v.Bindings[0].Wrapped || v.File != "web.go" || v.Column < 1 || v.Line < 1 {
			t.Fatal(v)
		}
	}
	if got[201].Value != "a,b" || got[201].ContentType != "text/csv" || got[200].ContentType != "text/plain" || got[200].Value != "later\n" {
		t.Fatal(r)
	}
}

func TestOnlyStaticTerminalCallsToOriginalWriter(t *testing.T) {
	for name, body := range map[string]string{
		"loop initializer":      `for w.WriteHeader(201); r.Method!=""; {w.Write([]byte("done"));return}`,
		"loop condition":        `for guard(w) {w.Write([]byte("done"));return}`,
		"loop post":             `for ; active; w.WriteHeader(201) {if ready {w.Write([]byte("done"));return}}`,
		"range":                 `for range values(w){http.NotFound(w,r);return}`,
		"switch":                `switch x:=before(w);x{case true: if ready{w.WriteHeader(201);return}}`,
		"select":                `select{case <-done(w):{w.WriteHeader(204);return}}`,
		"loop fallthrough":      `for i:=0;i<2;i++{use(w)};w.WriteHeader(204)`,
		"later code":            `http.NotFound(w,r); trace()`,
		"inner function":        `func(){http.NotFound(w,r)}()`,
		"other request":         `http.NotFound(w,other)`,
		"shadowed writer":       `if true { w:=backup; http.Error(w,"no",403);return }`,
		"reassigned writer":     `w=backup;http.Error(w,"no",403)`,
		"unknown writer":        `replace(&w);http.Error(w,"no",403)`,
		"shadowed package":      `http:=custom;http.Error(w,"no",403)`,
		"dynamic status":        `w.WriteHeader(code)`,
		"dynamic message":       `http.Error(w,reason,403)`,
		"dynamic destination":   `http.Redirect(w,r,next,302)`,
		"external destination":  `http.Redirect(w,r,"https://example.invalid",302)`,
		"dynamic type":          `w.Header().Set("Content-Type",kind);w.Write([]byte("text"))`,
		"no content":            `w.WriteHeader(204);w.Write([]byte("text"))`,
		"stream":                `w.Write([]byte("first"));w.Write([]byte("second"))`,
		"stream assignment":     `_,_=w.Write([]byte("first"));w.Write([]byte("second"))`,
		"nested stream":         `fmt.Fprintf(w,"first");if true { w.Write([]byte("second"));return }`,
		"nested dynamic status": `w.WriteHeader(code);if true {fmt.Fprint(w,"ok");return}`,
		"helper write":          `ok:=send(w,r); if ok {http.NotFound(w,r);return}`,
		"custom format":         `type text string;const label text="custom";fmt.Fprint(w,label)`,
		"invalid utf8":          `w.Write([]byte("\xff"))`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := fixture(t, `package api
import("net/http";"fmt")
func install(m *http.ServeMux) {
	m.HandleFunc("GET /clay",func(w http.ResponseWriter,r *http.Request){`+body+`})
}`)
			r, err := Go(dir)
			if err != nil || len(r.Responses) != 0 || len(r.Issues) == 0 {
				t.Fatalf("%v %+v", err, r)
			}
		})
	}
}

func TestPartialReportKeepsDiagnosticsAndNoRegistrationCode(t *testing.T) {
	dir := fixture(t, `package api
import "net/http"
func install(m *http.ServeMux){
	m.Handle("GET /raw-source-only",http.HandlerFunc(show))
	m.HandleFunc("GET /other",outside(show))
}
func show(w http.ResponseWriter,r *http.Request) {
	if gate("private condition") {
		http.Error(w,reason,400)
		return
	}
	http.NotFound(w,r)
}`)
	r, err := Go(dir)
	if err != nil || len(r.Responses) != 1 || len(r.Issues) != 2 || r.Responses[0].Bindings[0].Wrapped {
		t.Fatal(err, r)
	}
	if _, err := Generate(r, false); err == nil {
		t.Fatal("expected explicit partial generation")
	}
	data, err := Generate(r, true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data["responses.rb"]), "/raw-source-only") || strings.Contains(string(data["responses.rb"]), "gate") {
		t.Fatal("emitted dispatch or conditions")
	}
	var back Report
	if err := json.Unmarshal(data["responses.json"], &back); err != nil || len(back.Issues) != 2 || strings.Contains(string(data["responses.json"]), "private condition") {
		t.Fatal("unexpected report")
	}
}

func TestHeaderEffectsRequireCallerReview(t *testing.T) {
	dir := fixture(t, `package api
import "net/http"
func install(m *http.ServeMux){
	m.HandleFunc("GET /drafts",func(w http.ResponseWriter,r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Header.Get("X-Preview")!="" { http.NotFound(w,r);return }
		http.SetCookie(w,&http.Cookie{Name:"sample",Value:"unpublished"})
		http.Redirect(w,r,"/next",303)
	})
}`)
	r, err := Go(dir)
	if err != nil || len(r.Responses) != 2 || len(r.Issues) != 2 {
		t.Fatal(err, r)
	}
	if _, err := Generate(r, false); err == nil {
		t.Fatal("must require manual review")
	}
	out, err := Generate(r, true)
	if err != nil || strings.Contains(string(out["responses.rb"]), "unpublished") {
		t.Fatal("unexpected cookie")
	}
}

func TestFallthroughUsesOnlyReachingResponseState(t *testing.T) {
	for _, test := range []struct {
		before string
		code   int
	}{
		{`{ {w.WriteHeader(201)} }`, 201},
		{`{w.Write([]byte("first"))}`, 0},
		{`if draft { w.WriteHeader(201) }`, 0},
		{`if draft { w.WriteHeader(201) }else{w.WriteHeader(201)}`, 201},
		{`if draft { w.WriteHeader(201) }else if early{return}`, 0},
		{`if draft { w.WriteHeader(201) }else{return}`, 201},
		{`if draft { w.Write([]byte("first")) }else{return}`, 0},
		{`if check(w){return}`, 0},
	} {
		dir := fixture(t, `package web
 import "net/http"
 func routes(){http.HandleFunc("GET /path",func(w http.ResponseWriter,r *http.Request){`+test.before+`;w.Write([]byte("last"))})}`)
		got, err := Go(dir)
		if err != nil {
			t.Fatal(err)
		}
		if test.code == 0 {
			if len(got.Responses) != 0 || len(got.Issues) == 0 {
				t.Errorf("%s: %+v", test.before, got)
			}
		} else if len(got.Responses) != 1 || got.Responses[0].Status != test.code || len(got.Issues) != 0 {
			t.Errorf("%s: %+v", test.before, got)
		}
	}
}

func TestUnsupportedReturnRemainsVisibleBesideSuccess(t *testing.T) {
	dir := fixture(t, `package web
import("fmt";"net/http")
func routes(){http.HandleFunc("POST /entry",func(w http.ResponseWriter,r *http.Request){
 if r.Method=="POST"{fmt.Fprintf(w,"hello %s",r.Method);return}
 w.WriteHeader(204)
})}`)
	report, err := Go(dir)
	if err != nil || len(report.Responses) != 1 || report.Responses[0].Status != 204 || len(report.Issues) != 1 || report.Issues[0].Line != 4 {
		t.Fatal(report, err)
	}
	if _, err := Generate(report, false); err == nil {
		t.Fatal("dropped the unsupported branch")
	}
	if _, err := Generate(report, true); err != nil {
		t.Fatal(err)
	}
}

func TestReportWriterEffectsAtExit(t *testing.T) {
	for _, body := range []string{
		`fmt.Fprintf(w, "hello %s", r.Method); log.Print("done")`,
		`fmt.Fprintf(w, "hello %s", r.Method); log.Print("done"); return`,
		`{w.WriteHeader(201)}; if r.Method=="GET" {return}; log.Print("done")`,
		`if r.Method=="GET" { w.WriteHeader(201) } else {log.Print("done")}`,
		`w.Header().Set("Content-Type","application/json"); w.WriteHeader(204)`,
		`w.Header().Set("Content-Type","text/html"); w.WriteHeader(304)`,
	} {
		dir := fixture(t, `package web
import("fmt";"log";"net/http")
func routes(){http.HandleFunc("POST /entry",func(w http.ResponseWriter,r *http.Request){
 if r.Header.Get("X-Early")!=""{http.Error(w,"denied",403);return}
 `+body+`
})}`)
		got, err := Go(dir)
		if err != nil || len(got.Responses) != 1 || got.Responses[0].Status != 403 || len(got.Issues) == 0 {
			t.Errorf("%s: %+v %v", body, got, err)
		}
		if _, err := Generate(got, false); err == nil {
			t.Errorf("generated without review: %s", body)
		}
	}
}
