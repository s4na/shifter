package discovery

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func goSource(t *testing.T, dir, name, source string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestGoRegistrationOrder(t *testing.T) {
	dir := t.TempDir()
	goSource(t, dir, "dispatch.go", `package api
import h "net/http"
type station struct { routes *h.ServeMux }
func (s *station) install(){
	s.routes.HandleFunc("GET /{$}", s.Welcome)
	s.installGroups()
	addAssets(s, "/assets")
	s.routes.Handle(h.MethodPost+" /notes", check(s.Write))
}
func addAssets(s *station, prefix string) {
	s.routes.HandleFunc("GET "+prefix+"/{path...}", s.Download)
}
`)
	goSource(t, dir, "catalog.go", `package api
func (s *station) installGroups(){
	for _, group := range []string{"weekly", "monthly"} {
		prefix := "/plans/" + group
		s.routes.HandleFunc("GET "+prefix, s.List)
		s.routes.HandleFunc("PATCH "+prefix+"/{code}", s.protect(s.Patch))
	}
}
`)
	goSource(t, dir, "_disabled.go", "not Go")
	goSource(t, dir, "dispatch_test.go", "not Go")
	goSource(t, dir, "other.go", "//go:build ignore\n\nnot Go")
	report, err := Go(dir)
	if err != nil || len(report.Issues) > 0 {
		t.Fatalf("%v %+v", err, report.Issues)
	}
	var got []string
	for _, r := range report.Routes {
		got = append(got, fmt.Sprintf("%s:%d %s %s %s", r.File, r.Line, r.Method, r.Path, r.Target))
	}
	want := []string{
		"dispatch.go:5 GET / s.Welcome",
		"catalog.go:5 GET /plans/weekly s.List",
		"catalog.go:6 PATCH /plans/weekly/:code s.protect(s.Patch)",
		"catalog.go:5 GET /plans/monthly s.List",
		"catalog.go:6 PATCH /plans/monthly/:code s.protect(s.Patch)",
		"dispatch.go:11 GET /assets/*path s.Download",
		"dispatch.go:8 POST /notes check(s.Write)",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestGoReportsUnsupportedRegistrations(t *testing.T) {
	dir := t.TempDir()
	goSource(t, dir, "routes.go", `package api
func install(){
	m.HandleFunc("GET /one", func() { panic("private text") })
	m.HandleFunc(prefix+"/two", target)
	if enabled { m.HandleFunc("GET /three", target) }
	m.Handle("GET /four", gate("private text", target))
	m.HandleFunc("GET /catch/", target)
	m.HandleFunc("/any", target)
	m.HandleFunc("GET /{x}/{x}", target)
	pattern := "GET /five"
	if flag { pattern = "GET /six" }
	m.HandleFunc(pattern, target)
}
`)
	report, err := Go(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Routes) != 1 || !strings.HasPrefix(report.Routes[0].Target, "func@routes.go:3:") || strings.Contains(fmt.Sprint(report), "private text") {
		t.Fatal(report)
	}
	var lines []int
	for _, issue := range report.Issues {
		if issue.File != "routes.go" || issue.Reason == "" {
			t.Fatal(issue)
		}
		lines = append(lines, issue.Line)
	}
	if !slices.Equal(lines, []int{4, 5, 6, 7, 8, 9, 12}) {
		t.Fatal(report)
	}
}

func TestGoRejectsSymlinkAndMixedPackages(t *testing.T) {
	dir := t.TempDir()
	other := t.TempDir()
	goSource(t, other, "source.go", "package api")
	if err := os.Symlink(filepath.Join(other, "source.go"), filepath.Join(dir, "alias.go")); err != nil {
		t.Fatal(err)
	}
	if _, err := Go(dir); err == nil {
		t.Error("accepted a link outside the package")
	}
	goSource(t, other, "other.go", "package ui")
	if _, err := Go(other); err == nil {
		t.Error("accepted a mixed package")
	}
}

func TestGoUncertainDispatch(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		routes     int
	}{
		{"overlap", `a.HandleFunc("GET /logs/{day}", show); a.HandleFunc("GET /logs/latest", recent)`, 2},
		{"indirect registration", `alias := a.HandleFunc; alias("GET /day", page)`, 0},
		{"nested registration", `a.HandleFunc("GET /day", func() { a.HandleFunc("POST /late", add) })`, 1},
		{"multiple routers", `a.HandleFunc("GET /first", page); b.HandleFunc("GET /second", page)`, 2},
		{"early exit", `for _, v:=range []string{"x","y"} { if enabled {break}; a.HandleFunc("GET /"+v,page) }`, 0},
		{"literal parameter", `a.HandleFunc("GET /:literal",page)`, 0},
		{"literal wildcard", `a.HandleFunc("GET /*literal",page)`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			goSource(t, dir, "web.go", `package web
import "net/http"
func Setup(a,b *http.ServeMux) {
`+tc.body+"\n}")
			r, err := Go(dir)
			if err != nil || len(r.Routes) != tc.routes || len(r.Issues) != 1 {
				t.Fatalf("%v %+v", err, r)
			}
		})
	}
}

func TestGoLocalRouterOrder(t *testing.T) {
	dir := t.TempDir()
	goSource(t, dir, "site.go", `package site
type ordered struct{}
func (o *ordered) Handle(pattern string, page func()) {}
func Setup() {
	m := &ordered{}
	m.Handle("GET /notes/{topic}", page)
	extra(m)
}
func extra(mux *ordered) { mux.Handle("GET /notes/featured", featured) }
`)
	r, err := Go(dir)
	if err != nil || len(r.Issues) > 0 || len(r.Routes) != 2 || r.Routes[0].Path != "/notes/:topic" || r.Routes[1].Path != "/notes/featured" {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestGoGuardBeforeRegistration(t *testing.T) {
	for _, guard := range []string{"if disabled { return }", "switch mode { case 2: return }", "if invalid { panic(err) }"} {
		dir := t.TempDir()
		goSource(t, dir, "site.go", `package site
func Setup(m *Mux) {
	m.HandleFunc("GET /open", func() { return })
	`+guard+`
	add(m)
	m.HandleFunc("GET /later", page)
}
func add(m *Mux) { m.HandleFunc("GET /preview", page) }
`)
		r, err := Go(dir)
		if err != nil || len(r.Routes) != 3 || len(r.Issues) != 1 || r.Issues[0].Line != 4 {
			t.Fatalf("%s: %v %+v", guard, err, r)
		}
	}
}

func TestGoMutableHelperReceiver(t *testing.T) {
	dir := t.TempDir()
	goSource(t, dir, "site.go", `package site
func Setup(a,b *Mux) { add(a,b) }
func add(m,other *Mux) {
	m.HandleFunc("GET /north", page)
	m = other
	m.HandleFunc("GET /south", page)
}
`)
	r, err := Go(dir)
	if err != nil || len(r.Routes) != 2 || len(r.Issues) == 0 {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestReplacedRouterField(t *testing.T) {
	for _, change := range []string{"s.mux = other", "alias := s; alias.mux = other", "replace(&s.mux)", "*s = next"} {
		dir := t.TempDir()
		goSource(t, dir, "api.go", `package api
type Server struct { mux *Mux }
func (s *Server) Init() {
	s.mux.HandleFunc("GET /primary", page)
	`+change+`
	s.mux.HandleFunc("GET /replacement", page)
}`)
		r, err := Go(dir)
		if err != nil || len(r.Routes) != 2 || len(r.Issues) == 0 {
			t.Fatalf("%s: %v %+v", change, err, r)
		}
	}
}

func TestGoRouterLifetime(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		shared     bool
	}{
		{"factory", `func install(){build("/north");build("/south")}
func build(path string)*Mux { m:=new(Mux); m.HandleFunc("GET "+path, page); return m }`, false},
		{"loop", `func install(){for _,path:=range []string{"/north","/south"}{var m Mux;m.HandleFunc("GET "+path,page)}}`, false},
		{"shared", `func install(){m:=new(Mux); add(m,"/north"); add(m,"/south")}
func add(m *Mux,path string){m.HandleFunc("GET "+path,page)}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			goSource(t, dir, "api.go", "package api\ntype Mux struct{}\n"+tc.body)
			r, err := Go(dir)
			if err != nil || len(r.Routes) != 2 || (len(r.Issues) == 0) != tc.shared {
				t.Fatal(err, r)
			}
		})
	}
}

func TestIndirectRegistrationHelpers(t *testing.T) {
	for _, tc := range []struct{ name, helper, caller string }{
		{"conditional alias", "func install()", "func setup() { f := install; if enabled { f() } }"},
		{"package variable", "func install()", "var f = install"},
		{"argument", "func install()", "func setup() { schedule(install) }"},
		{"method value", "func (s *Site) install()", "func setup(s *Site) { f := s.install; if enabled { f() } }"},
		{"method expression", "func (s *Site) install()", "var f = (*Site).install"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			goSource(t, root, "routes.go", `package web
import "net/http"
var m = http.NewServeMux()
type Site struct{}
func always() { m.HandleFunc("GET /public", page) }
`+tc.helper+` { m.HandleFunc("GET /preview", page) }
`)
			goSource(t, root, "setup.go", "package web\n"+tc.caller)
			report, err := Go(root)
			if err != nil || len(report.Routes) != 1 || report.Routes[0].Path != "/public" ||
				len(report.Issues) != 1 || report.Issues[0].File != "setup.go" || report.Issues[0].Line != 2 {
				t.Fatalf("%v %+v", err, report)
			}
		})
	}
}

func TestDirectAndIndirectCallsToSameHelper(t *testing.T) {
	root := t.TempDir()
	goSource(t, root, "setup.go", `package web
import "net/http"
var m = http.NewServeMux()
func install(pattern string) { m.HandleFunc(pattern, page) }
func setup() {
	(install)("GET /open")
	add := install
	if enabled { add("GET /preview") }
}
`)
	report, err := Go(root)
	if err != nil || len(report.Routes) != 1 || report.Routes[0].Path != "/open" ||
		len(report.Issues) != 1 || report.Issues[0].Line != 7 {
		t.Fatalf("%v %+v", err, report)
	}
}

func TestRouterInitializer(t *testing.T) {
	for _, tt := range []struct {
		decl           string
		routes, issues int
	}{
		{"var mux = setup()", 1, 0},
		{"var mux = func() *Mux { return setup() }()", 1, 0},
		{"var mux = (func() *Mux { if enabled {return setup()};return nil })()", 0, 2},
		{"var mux = func() *Mux { return func() *Mux { return setup() }() }()", 1, 0},
		{`var mux = func(path string) *Mux { m:=new(Mux);m.HandleFunc(path,page);return m }("GET /preview"); var f=setup`, 1, 1},
		{"var mux = identity(setup())", 1, 0},
		{"var size = unsafe.Sizeof(setup())", 0, 1},
		{"var muxes = []*Mux{setup()}", 1, 0},
		{"var maybe = enabled && setup() != nil", 0, 1},
		{"var mux = (setup() != nil) || enabled", 1, 0},
		{"var mux = (setup)(); var alias = setup", 1, 1},
		{"var deferred = func() { if enabled { setup() } }", 0, 1},
		{"var deferred = func() { var inner = setup(); _ = inner }", 0, 1},
		{"var mux = setup(); var callback = again; func again() { setup() }", 1, 1},
	} {
		root := t.TempDir()
		goSource(t, root, "routes.go", `package web
type Mux struct{}
func setup() *Mux {
 m:=new(Mux)
 m.HandleFunc("GET /public", page)
 return m
}
`+tt.decl)
		report, err := Go(root)
		if err != nil || len(report.Routes) != tt.routes || len(report.Issues) != tt.issues {
			t.Fatalf("%s: %v %+v", tt.decl, err, report)
		}
	}
}

func TestPackageInitializerArguments(t *testing.T) {
	root := t.TempDir()
	goSource(t, root, "routes.go", `package web
type Mux struct{}
var first,second = setup("/one"),setup("/two")
func setup(path string) *Mux {
 m:=new(Mux)
 m.HandleFunc("GET "+path,page)
 return m
}
`)
	report, err := Go(root)
	if err != nil || len(report.Routes) != 2 || report.Routes[0].Path != "/one" || report.Routes[1].Path != "/two" || len(report.Issues) == 0 {
		t.Fatal(err, report)
	}
}

func TestDirectGenericRegistrationCalls(t *testing.T) {
	dir := t.TempDir()
	goSource(t, dir, "registrations.go", `package site
type Mux struct{}
var m Mux
func install[T any](path string){m.HandleFunc("GET "+path, page)}
func register[A, B any](path string){m.HandleFunc("GET "+path, page)}
func setup() { install[int]("/one"); (register[string, int])("/two") }
`)
	r, err := Go(dir)
	if err != nil || len(r.Routes) != 2 || len(r.Issues) != 0 || r.Routes[0].Path != "/one" || r.Routes[1].Path != "/two" {
		t.Fatal(err, r)
	}
}

func TestInitializerExitRequiresRegistration(t *testing.T) {
	for _, tt := range []struct {
		body string
		warn bool
	}{
		{"return func() int { return 2 }()", false},
		{"return func() int { install(); return 2 }()", true},
	} {
		root := t.TempDir()
		goSource(t, root, "entry.go", `package site
type Mux struct{}
var m Mux
var flag bool
func install(){ m.HandleFunc("GET /open", page) }
var value = func() int { if flag { return 1 }; `+tt.body+` }()`)
		r, err := Go(root)
		if err != nil || len(r.Routes) != 1 || (len(r.Issues) > 0) != tt.warn {
			t.Fatal(err, r)
		}
	}
}

func TestExitBeforeUnrelatedLiteral(t *testing.T) {
	root := t.TempDir()
	goSource(t, root, "site.go", `package web
type Mux struct{}
func Setup(m *Mux, disabled bool) {
 m.HandleFunc("GET /public",page)
 if disabled {return}
 func(){println("done")}()
}`)
	r, err := Go(root)
	if err != nil || len(r.Routes) != 1 || len(r.Issues) != 0 {
		t.Fatal(err, r)
	}
}

func TestGoFatalSetupChecks(t *testing.T) {
	for _, tc := range []struct {
		before, check string
		accepted      bool
	}{
		{"", "if issue != nil { panic(issue) }", true},
		{"", "if issue != nil { return }", false},
		{"", "if issue != nil { panic(other) }", false},
		{"panic := func(error) {}", "if issue != nil { panic(issue) }", false},
		{"defer absorb()", "if issue != nil { panic(issue) }", false},
		{"go start()", "if issue != nil { panic(issue) }", false},
		{`http.HandleFunc("GET /first", first)`, "if issue != nil { panic(issue) }", false},
	} {
		dir := t.TempDir()
		goSource(t, dir, "service.go", `package main
import "net/http"
func main() {
	var issue, other error
	`+tc.before+"\n"+tc.check+`
	http.HandleFunc("GET /{bucket...}", serve)
}`)
		report, err := Go(dir)
		if err != nil || (len(report.Issues) == 0) != tc.accepted ||
			len(report.Routes) == 0 || !report.Routes[len(report.Routes)-1].EmptyTail {
			t.Errorf("%+v: %+v, %v", tc, report, err)
		}
	}
}
