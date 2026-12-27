package goinput

import (
	"strings"
	"testing"
)

const localHandlers = `package web
import (
	web "net/http"
	"io"
)
type handler = func(web.ResponseWriter,*web.Request)
func deny(w web.ResponseWriter,r *web.Request){w.WriteHeader(403)}
func guard(next handler) handler { return deny }
func install(next *handler) { *next=deny }
func authenticate() {}
func allow(r *web.Request) bool { return false }
func register(){
 first:=func(w web.ResponseWriter, r *web.Request){io.WriteString(w,"open")}
 second:=func(w web.ResponseWriter, r *web.Request){w.WriteHeader(202)}
 web.HandleFunc("GET /entry",first)
 web.HandleFunc("GET /home",first)
 web.HandleFunc("POST /book",second)
}`

func TestDirectLocalHandlers(t *testing.T) {
	report := goTestApp(t, localHandlers)
	if len(report.Issues) != 0 || len(report.Endpoints) != 3 {
		t.Fatal(report)
	}
	for i, e := range report.Endpoints {
		if i == 2 {
			if e.Status != 202 || e.Kind != "empty" {
				t.Fatal(e)
			}
		} else if e.Status != 200 || e.Body != "open" {
			t.Fatal(e)
		}
	}
}

func TestLocalHandlersRequireDirectUse(t *testing.T) {
	for _, change := range [][2]string{
		{"second:=", "first=deny;second:="},
		{"second:=", "saved:=first;install(&saved);second:="},
		{"second:=", "authenticate();second:="},
		{"second:=", "install(&first);second:="},
		{"second:=", "first=guard(first);second:="},
		{"w.WriteHeader(202)", "first=deny;w.WriteHeader(202)"},
		{"w.WriteHeader(202)", "install(&first);w.WriteHeader(202)"},
		{`/entry",first`, `/entry",guard(first)`},
	} {
		got := goTestApp(t, strings.Replace(localHandlers, change[0], change[1], 1))
		if len(got.Endpoints) != 0 || len(got.Issues) != 3 {
			t.Errorf("%q: %+v", change[1], got)
		}
	}
}

func TestLocalHandlersDoNotBypassBodyChecks(t *testing.T) {
	src := strings.Replace(localHandlers, "io.WriteString", "if !allow(r){return};io.WriteString", 1)
	report := goTestApp(t, src)
	if len(report.Endpoints) != 1 || report.Endpoints[0].Status != 202 || len(report.Issues) != 2 {
		t.Fatal(report)
	}
}

func TestLocalHandlerShadowsPackageFunction(t *testing.T) {
	source := `package app
import h "net/http"
func serve(w h.ResponseWriter,_ *h.Request){w.WriteHeader(201)}
func direct() *h.ServeMux{
 serve:=func(w h.ResponseWriter,_ *h.Request){w.WriteHeader(404)}
 m:=h.NewServeMux()
 m.HandleFunc("GET /right",serve)
 return m
}`
	report := goTestApp(t, source)
	if len(report.Issues) != 0 || len(report.Endpoints) != 1 || report.Endpoints[0].Status != 404 {
		t.Fatal(report)
	}
}
