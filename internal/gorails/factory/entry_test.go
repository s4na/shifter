package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func inspectSource(t *testing.T, source string) (Entry, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "panel.go"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	return Inspect(dir)
}

const simpleFactory = `package main
import "net/http"
func board() http.Handler {
 mux:=http.NewServeMux()
 mux.HandleFunc("GET /panel",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)})
 return mux
}
func guard(next http.Handler) http.Handler {
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
 if r.Header.Get("X-Pass")=="" {w.WriteHeader(403);return}
 next.ServeHTTP(w,r)
 })
}
`

func TestDirectServerHandoff(t *testing.T) {
	for _, body := range []string{
		`http.ListenAndServe(":8080",board())`,
		`srv:=http.Server{Addr:":8080",Handler:board()}; srv.ListenAndServe()`,
	} {
		e, err := inspectSource(t, simpleFactory+"func main(){"+body+"}")
		if err != nil || len(e.Report.Routes) != 1 {
			t.Errorf("direct handoff %q failed: %v", body, err)
		}
	}
}

func TestLoggedListener(t *testing.T) {
	base := strings.Replace(simpleFactory, `import "net/http"`, `import ("net/http";"log")`, 1)
	code := base + `func main(){srv:=http.Server{Handler:board()};log.Fatal(srv.ListenAndServe())}`
	if _, err := inspectSource(t, code); err != nil {
		t.Fatal(err)
	}
}

func TestNoAlternateHandler(t *testing.T) {
	const server = `srv:=http.Server{Handler:board()};`
	for _, tc := range []struct{ name, body string }{
		{"helper", server + `secure(&srv);srv.ListenAndServe()`},
		{"alias", server + `other:=&srv;other.Handler=guard(other.Handler);srv.ListenAndServe()`},
		{"address", server + `(&srv).Handler=guard(board());srv.ListenAndServe()`},
		{"same name", `board:=func()http.Handler{return guard(board())};http.ListenAndServe(":8080",board())`},
		{"unused listener", `if false {http.ListenAndServe(":8080",board())}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := simpleFactory + `func secure(s *http.Server){s.Handler=guard(s.Handler)}
 func main(){` + tc.body + "}"
			requireRejection(t, source, "unverified server handoff")
		})
	}
}

func TestRejectServerContextHooks(t *testing.T) {
	for _, hook := range []string{
		`BaseContext:func(net.Listener) context.Context{return context.WithValue(context.Background(),"locked",true)}`,
		`ConnContext:func(ctx context.Context,c net.Conn)context.Context{return context.WithValue(ctx,"locked",true)}`,
	} {
		source := strings.Replace(simpleFactory, `import "net/http"`, `import ("net/http";"net";"context")`, 1)
		source = strings.Replace(source, "w.WriteHeader(204)", `if r.Context().Value("locked")!=nil{w.WriteHeader(403);return};w.WriteHeader(204)`, 1)
		source += `func main(){s:=http.Server{Handler:board(),` + hook + `};s.ListenAndServe()}`
		requireRejection(t, source, "unverified server handoff")
	}
}

func TestReceiverIdentity(t *testing.T) {
	base := strings.Replace(simpleFactory, "func board()", `type Panel struct{}
func (p *Panel) board()`, 1)
	direct := base + `func main(){p:=Panel{};s:=http.Server{Handler:p.board()};s.ListenAndServe()}`
	if e, err := inspectSource(t, direct); err != nil || e.Owner != "Panel" {
		t.Fatalf("missing method factory: %v", err)
	}
	other := base + `type Restricted struct{}
 func (Restricted) board()http.Handler {p:=Panel{};return guard(p.board())}
 func main(){p:=Restricted{};http.ListenAndServe(":8080",p.board())}`
	requireRejection(t, other, "unverified server handoff")
}

func TestIndependentDatabaseFields(t *testing.T) {
	base := strings.Replace(simpleFactory, `import "net/http"`, `import ("net/http";db "database/sql")`, 1)
	base = strings.Replace(base, "func board()", "func (p *Panel) board()", 1)
	for _, field := range []string{"first,second *db.DB", "first *db.DB;second *db.DB"} {
		requireRejection(t, base+"type Panel struct{"+field+"}", "multiple database fields")
	}
	if _, err := inspectSource(t, base+"type Panel struct{pool *db.DB}"); err != nil {
		t.Fatal(err)
	}
}

func requireRejection(t *testing.T, source, reason string) {
	t.Helper()
	if _, err := inspectSource(t, source); err == nil || !strings.Contains(err.Error(), reason) {
		t.Fatalf("expected %q, got %v", reason, err)
	}
}
