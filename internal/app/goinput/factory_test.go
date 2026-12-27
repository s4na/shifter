package goinput

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/discovery"
)

const serverExample = `package main
import (
  h "net/http"
  "encoding/json"
  "log"
)
type studio struct{}
func (s studio) build() h.Handler {
  box := h.NewServeMux()
  box.HandleFunc("GET /palette", func(w h.ResponseWriter, r *h.Request) {
    json.NewEncoder(w).Encode(map[string]int{"colors": 4})
  })
  box.HandleFunc("POST /paint", paint)
  return box
}
func paint(w h.ResponseWriter, r *h.Request) { w.WriteHeader(202) }
func preview(h.Handler) {}
func protect(next h.HandlerFunc) h.HandlerFunc {
  return func(w h.ResponseWriter, r *h.Request) { w.WriteHeader(403) }
}
func main() {
  s := studio{}
  server := &h.Server{Handler: s.build(), Addr: ":9000"}
  log.Fatal(server.ListenAndServe())
}
`

func inspectServer(t *testing.T, source string) (routes.Report, endpoint.Report) {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "web.go"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	reg, err := discovery.Go(root)
	if err != nil {
		t.Fatal(err)
	}
	app, err := Inspect(root, reg)
	if err != nil {
		t.Fatal(err)
	}
	return reg, app
}

func TestFreshMuxServedByMain(t *testing.T) {
	prefix, _, _ := strings.Cut(serverExample, "server :=")
	for _, code := range []string{
		serverExample,
		prefix + `h.ListenAndServe(":8081",s.build())}`,
		prefix + `log.Fatal(h.ListenAndServe(":8081",s.build()))}`,
		strings.NewReplacer("(s studio) build() h.Handler", "build() *h.ServeMux",
			"s := studio{}", "", "s.build()", "build()", "&h.Server", "h.Server",
			"log.Fatal(server.ListenAndServe())", "server.ListenAndServe()").Replace(serverExample),
	} {
		reg, app := inspectServer(t, code)
		if len(reg.Routes) != 2 || len(app.Issues) != 0 || len(app.Endpoints) != 2 ||
			app.Endpoints[0].Kind != "json" || app.Endpoints[0].Route.Path != "/palette" ||
			app.Endpoints[1].Status != 202 || app.Endpoints[1].Route.Method != "POST" {
			t.Fatalf("routes: %+v, application: %+v", reg, app)
		}
	}
}

func TestSeparateFactoryUsesAndMiddlewareRemainUnresolved(t *testing.T) {
	for _, other := range []string{"preview(s.build())", "unused := s.build(); preview(unused)", "if flag { preview(s.build()); return }"} {
		source := strings.NewReplacer("server :=", other+";server :=", "paint\", paint)", "paint\", protect(paint))").Replace(serverExample)
		reg, app := inspectServer(t, source)
		if len(reg.Routes) != 2 || reg.Routes[0].Path != "/palette" || reg.Routes[1].Path != "/paint" ||
			len(reg.Issues) == 0 || len(app.Issues) != len(reg.Issues)+1 ||
			len(app.Endpoints) != 1 || app.Endpoints[0].Route.Path != "/palette" {
			t.Fatalf("extra use %q: routes %+v, app %+v", other, reg, app)
		}
	}
}

func TestFactoryRequiresFreshRouterAndDirectServing(t *testing.T) {
	prefix, _, _ := strings.Cut(serverExample, "server :=")
	for _, bad := range []string{
		`h.ListenAndServe(":8081", guard(s.build()))`,
		`custom.ListenAndServe(":8081", s.build())`,
		`h.ListenAndServe(choose(s.build()), s.build())`,
	} {
		_, app := inspectServer(t, prefix+bad+"}")
		if len(app.Endpoints) != 0 || len(app.Issues) == 0 {
			t.Errorf("accepted %s: %+v", bad, app)
		}
	}
	for _, change := range [][2]string{
		{"return box", "return guard(box)"},
		{"return box", "return h.NewServeMux()"},
		{"h.NewServeMux()", "h.DefaultServeMux"},
		{"box := h.NewServeMux()", "box := custom.NewServeMux()"},
		{"json.NewEncoder(w)", "preview(box);json.NewEncoder(w)"},
		{"box.HandleFunc", "install(box);box.HandleFunc"},
		{"Handler: s.build()", "Handler: guard(s.build())"},
		{"Handler: s.build()", "Handler: s.build(), ConnContext: decorate"},
		{"&h.Server", "&custom.Server"},
		{"log.Fatal(", "server.Handler = guard(server.Handler);log.Fatal("},
		{"server.ListenAndServe()", "other.ListenAndServe()"},
	} {
		source := strings.Replace(serverExample, change[0], change[1], 1)
		_, app := inspectServer(t, source)
		if len(app.Endpoints) != 0 || len(app.Issues) == 0 {
			t.Errorf("accepted %s: %+v", change[1], app)
		}
	}
}
