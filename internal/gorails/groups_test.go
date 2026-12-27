package gorails

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Run only this synthetic package. The factory itself has no registrations:
// both the builder and its helpers have to be present in the generated code.
func TestComposedRoutes(t *testing.T) {
	dir := t.TempDir()
	for file, source := range map[string]string{
		"go.mod": "module example.test/studio\n\ngo 1.26\n",
		"new.go": `package studio
import "net/http"
type Easel struct { mux *http.ServeMux }
func openStudio() http.Handler {
 e:=&Easel{mux:http.NewServeMux()}
 e.pages()
 end(e.mux)
 return e.mux
}
func end(m *http.ServeMux) {
 m.HandleFunc("GET /{dots...}",func(w http.ResponseWriter,r *http.Request){w.Write([]byte("dots:"+r.PathValue("dots")))})
 m.HandleFunc("DELETE /eraser",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)})
}`,
		"pages.go": `package studio
import h "net/http"
func (e *Easel) pages() {
 e.mux.Handle(h.MethodGet+" /paint/{pigment}", border(e.check(h.HandlerFunc(e.draw))))
}
func border(next h.Handler) h.Handler {
 return h.HandlerFunc(func(w h.ResponseWriter,r *h.Request) {
  w.Header().Set("X-Border","dashed")
  next.ServeHTTP(w,r)
 })
}
func (e *Easel) check(next h.Handler) h.Handler {
 return h.HandlerFunc(func(w h.ResponseWriter,r *h.Request) {
  if r.Header.Get("X-Shape")!="arc" {w.WriteHeader(403);return}
  next.ServeHTTP(w,r)
 })
}
func (e *Easel) draw(w h.ResponseWriter,r *h.Request) {
 w.Header().Set("X-Paper","rough")
 w.Write([]byte("paint "+r.PathValue("pigment")))
}`,
		"pages_test.go": `package studio
import ("net/http/httptest"; "testing")
func TestStudio(t *testing.T) {
 handler:=openStudio()
 for _, c:=range []struct{method,path,shape string; status int; border,paper,body string}{
  {"GET","/paint/cobalt","arc",200,"dashed","rough","paint cobalt"},
  {"GET","/paint/clay","dot",403,"dashed","",""},
  {"GET","/","",200,"","","dots:"},
  {"GET","/canvas/color","",200,"","","dots:canvas/color"},
  {"DELETE","/eraser","",204,"","",""},
 } {
  w:=httptest.NewRecorder()
  r:=httptest.NewRequest(c.method,c.path,nil)
  r.Header.Set("X-Shape",c.shape)
  handler.ServeHTTP(w,r)
  if w.Code!=c.status || w.Header().Get("X-Border")!=c.border || w.Header().Get("X-Paper")!=c.paper || w.Body.String()!=c.body {t.Fatal(w)}
 }
}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	dest := generatedAPI(t, dir)
	goTest := exec.Command("go", "test", "-count=1", ".")
	goTest.Dir = dir
	goTest.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off")
	if out, err := goTest.CombinedOutput(); err != nil {
		t.Fatalf("Go example: %v\n%s", err, out)
	}
	rails := exec.Command("ruby", "-rrack/mock", "-r./config/environment", "-e", `
  client=Rack::MockRequest.new(Rails.application)
  [
    ["GET", "/paint/cobalt", "arc", [200, "dashed", "rough", "paint cobalt"]],
    ["GET", "/paint/clay", "dot", [403, "dashed", nil, ""]],
    ["GET", "/", "", [200, nil, nil, "dots:"]],
    ["GET", "/canvas/color", "", [200, nil, nil, "dots:canvas/color"]],
    ["DELETE", "/eraser", "", [204, nil, nil, ""]]
  ].each do |method, path, shape, expected|
    response = client.request(method, path, "HTTP_HOST" => "localhost", "HTTP_X_SHAPE" => shape)
    actual = [response.status, response["X-Border"], response["X-Paper"], response.body]
    abort actual.inspect unless actual == expected
  end
 `)
	rails.Dir = dest
	if out, err := rails.CombinedOutput(); err != nil {
		t.Fatalf("Rails example: %v\n%s", err, out)
	}
}
