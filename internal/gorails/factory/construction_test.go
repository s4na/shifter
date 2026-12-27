package factory

import (
	"strings"
	"testing"
)

const groups = `package example
import h "net/http"
type Album struct { pages *h.ServeMux }
func build() h.Handler {
 a:=&Album{pages:h.NewServeMux()}
 a.attach()
 footer(a.pages)
 return a.pages
}
func (a *Album) attach() {
 a.pages.Handle(h.MethodGet+" /swatch/{color}", a.tag(h.HandlerFunc(a.paint)))
 a.palette()
}
func (b *Album) palette() {
 b.pages.HandleFunc("GET /palette", b.paint)
}
func footer(m *h.ServeMux) {
 m.HandleFunc("POST /finish", func(w h.ResponseWriter,r *h.Request) {w.WriteHeader(204)})
}
func (a *Album) tag(next h.Handler) h.Handler {
 return h.HandlerFunc(func(w h.ResponseWriter, r *h.Request) {
  w.Header().Set("X-Frame","thin")
  next.ServeHTTP(w,r)
 })
}
func (a *Album) paint(w h.ResponseWriter,r *h.Request) { w.WriteHeader(201) }
`

func TestRegistrationHelpers(t *testing.T) {
	entry, err := inspectSource(t, groups)
	if err != nil {
		t.Fatal(err)
	}
	if entry.Name != "build" || entry.Owner != "" || len(entry.Report.Routes) != 3 {
		t.Fatal(entry.Report)
	}
	for i, path := range []string{"/swatch/:color", "/palette", "/finish"} {
		if entry.Report.Routes[i].Path != path {
			t.Fatal(entry.Report)
		}
	}
}

func TestRegistrationHelperBoundaries(t *testing.T) {
	for _, tc := range []struct{ name, before, after string }{
		{"conditional", "a.attach()", "if yes {a.attach()}"},
		{"side effect", "a.palette()", "mutate(); a.palette()"},
		{"nested effect", "a.palette()", "touch().palette()"},
		{"duplicate", "a.palette()", "a.palette();a.palette()"},
		{"cycle", "a.palette()", "a.palette();a.attach()"},
		{"other mux", "footer(a.pages)", "footer(h.NewServeMux())"},
		{"other receiver", "a.attach()", "other.attach()"},
		{"shadowing", "a.attach()", "b := a; b.attach()"},
		{"reassignment", "a.palette()", "a.pages = h.NewServeMux();a.palette()"},
		{"other return", "return a.pages", "return h.NewServeMux()"},
		{"wrapper effect", "return h.HandlerFunc(", "mutate(); return h.HandlerFunc("},
		{"named return", "tag(next h.Handler) h.Handler", "tag(next h.Handler) (capture h.Handler)"},
		{"captured write", "next.ServeHTTP(w,r)", "next=nil;next.ServeHTTP(w,r)"},
		{"captured address", "next.ServeHTTP(w,r)", "replace(&next);next.ServeHTTP(w,r)"},
		{"stateful owner", "pages *h.ServeMux", "pages *h.ServeMux; visits int"},
		{"unknown mux", "pages *h.ServeMux", "pages *Custom"},
		{"other type", "m *h.ServeMux", "m *Custom"},
		{"other import", `"net/http"`, `"example.test/http"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := inspectSource(t, strings.Replace(groups, tc.before, tc.after, 1)); err == nil {
				t.Fatal("accepted unsafe registration helper")
			}
		})
	}
}

func TestLocalMuxHelpers(t *testing.T) {
	const src = `package example
import "net/http"
type Archive struct{}
func (a *Archive) build() http.Handler {
 m:=http.NewServeMux()
 a.attach(m)
 return m
}
func (a *Archive) attach(m *http.ServeMux) {
 m.HandleFunc("GET /bind",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(202)})
}`
	entry, err := inspectSource(t, src)
	if err != nil || entry.Name != "build" || entry.Owner != "Archive" || len(entry.Report.Routes) != 1 {
		t.Fatalf("missing method factory: %v", err)
	}
}

func TestComposedListener(t *testing.T) {
	const header = `package main
import "net/http"
`
	const helper = `func attach(m *http.ServeMux) {m.HandleFunc("GET /bind",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)})}
`
	const factory = `func build() http.Handler {m:=http.NewServeMux();attach(m);return m}
`
	const serve = `func main(){http.ListenAndServe(":8080",build())}`
	for _, body := range []string{
		helper + `func main(){m:=http.NewServeMux();attach(m);http.ListenAndServe(":8080",m)}`,
		`func main(){http.HandleFunc("GET /bind",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)});http.ListenAndServe(":8080",nil)}`,
		helper + factory + serve,
	} {
		entry, err := inspectSource(t, header+body)
		if err != nil || len(entry.Report.Routes) != 1 {
			t.Errorf("%s: %v", body, err)
		}
	}
	for _, change := range []string{
		`func main(){build();http.ListenAndServe(":8080",build())}`,
		`func main(){attach(http.NewServeMux());http.ListenAndServe(":8080",build())}`,
		serve + "\n" + `func other() {build()}`,
		serve + "\n" + `var another = attach`,
	} {
		if _, err := inspectSource(t, header+helper+factory+change); err == nil {
			t.Errorf("accepted extra registration: %s", change)
		}
	}
}

func TestCapturedMethodReceivers(t *testing.T) {
	const input = `package example
import "net/http"
type Tally int
const start Tally = 0
func (n *Tally) mark() { (*n)++ }
func (n Tally) full() bool { return n >= 2 }
type Tray struct{ Tally }
func build() http.Handler {
 m:=http.NewServeMux()
 m.HandleFunc("POST /stamp", limit(start))
 return m
}
func limit(count Tally) http.HandlerFunc {
 return func(w http.ResponseWriter, r *http.Request) {
  // update
  if count.full() { w.WriteHeader(403); return }
  w.WriteHeader(204)
 }
}`
	for _, tc := range []struct {
		name, change      string
		promoted, allowed bool
	}{
		{"implicit address", "count.mark()", false, false},
		{"method value", "update := count.mark; update()", false, false},
		{"promoted method", "count.mark()", true, false},
		{"promoted method value", "update := count.mark; update()", true, false},
		{"embedded field", "count.Tally.mark()", true, false},
		{"value receiver", "", false, true},
		{"promoted value receiver", "", true, true},
		{"local copy", "count := count; count.mark()", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.Replace(input, "// update", tc.change, 1)
			if tc.promoted {
				src = strings.NewReplacer("func build()", "func (t Tray) build()", "limit(start)", "limit(t)", "count Tally", "count Tray").Replace(src)
			}
			if _, err := inspectSource(t, src); (err == nil) != tc.allowed {
				t.Fatalf("expected allowed=%v, got %v", tc.allowed, err)
			}
		})
	}
}
