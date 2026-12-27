package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Use an in-memory connection to check net/http's final wire headers.
// httptest.ResponseRecorder sniffs a content type even for a zero-byte write.
const emptyWireTest = `package main
import (
 "bufio"
 "fmt"
 "io"
 "net"
 "net/http"
 "testing"
 "time"
)
type once struct{net.Conn}
func (l *once) Accept()(net.Conn,error){
 c:=l.Conn
 if c==nil{return nil,net.ErrClosed}
 l.Conn=nil
 return c,nil
}
func(l *once) Close()error{return nil}
func(l *once) Addr()net.Addr{return &net.TCPAddr{}}

func TestReply(t *testing.T){
 handler,err:=Handler(nil)
 if err!=nil{t.Fatal(err)}
 for _,tc:=range []struct{path string; code int; media string}{
  {"/zero",200,""},{"/print",200,""},{"/accepted",202,""},
  {"/typed",200,"text/csv"},{"/implicit",200,""},{"/none",204,""},
 }{
  server, client:=net.Pipe()
  client.SetDeadline(time.Now().Add(5*time.Second))
  go http.Serve(&once{server},handler)
  fmt.Fprintf(client,"GET %s HTTP/1.1\r\nHost: example.invalid\r\nConnection: close\r\n\r\n",tc.path)
  response,err:=http.ReadResponse(bufio.NewReader(client),nil)
  if err!=nil{t.Fatal(err)}
  data,err:=io.ReadAll(response.Body)
  response.Body.Close()
  client.Close()
  if err!=nil||len(data)!=0||response.StatusCode!=tc.code||response.Header.Get("Content-Type")!=tc.media{
   t.Fatal(tc.path,response.Header,response.StatusCode,string(data),err)
  }
 }
}`

func TestEmptyGoResponsesOnTheWire(t *testing.T) {
	root := t.TempDir()
	appFile(t, root, "go.mod", "module example.invalid/replies\n\ngo 1.26\n")
	appFile(t, root, "api.go", `package main
import("net/http";"fmt";"io")
func router()http.Handler{
 m:=http.NewServeMux()
 m.HandleFunc("GET /zero",func(w http.ResponseWriter,r *http.Request){w.Write([]byte(""))})
 m.HandleFunc("GET /print",func(w http.ResponseWriter,r *http.Request){fmt.Fprint(w,"")})
 m.HandleFunc("GET /accepted",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(202);io.WriteString(w,"")})
 m.HandleFunc("GET /typed",func(w http.ResponseWriter,r *http.Request){w.Header().Set("Content-Type","text/csv");w.Write([]byte(""))})
 m.HandleFunc("GET /implicit",func(w http.ResponseWriter,r *http.Request){})
 m.HandleFunc("GET /none",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)})
 return m
}`)
	testGo := func(dir string) {
		appFile(t, dir, "reply_test.go", emptyWireTest)
		projectProcess(t, dir, "go", "test", "-count=1", ".")
	}
	appFile(t, root, "adapter_test.go", `package main
import("database/sql";"net/http")
func Handler(_ *sql.DB)(http.Handler,error){return router(),nil}`)
	testGo(root)
	rails := filepath.Join(t.TempDir(), "rack")
	if err := run([]string{"app", "to-rails", root, rails}); err != nil {
		t.Fatal(err)
	}
	restored := filepath.Join(t.TempDir(), "server")
	if err := run([]string{"app", "to-go", rails, restored}); err != nil {
		t.Fatal(err)
	}
	projectProcess(t, rails, "ruby", "-e", `require_relative "config/environment"
 client=Rack::MockRequest.new(Rails.application)
 %w[zero print accepted typed implicit none].each do |path|
  response=client.get("/"+path)
  code={"accepted"=>202,"none"=>204}.fetch(path,200)
  media="text/csv" if path=="typed"
  abort [path,response.status,response["Content-Type"],response.body].inspect unless response.status==code && response["Content-Type"]==media && response.body.empty?
 end`)
	testGo(restored)
}

func TestBodylessRackHeadersNeedReview(t *testing.T) {
	for _, status := range []string{"204", "304"} {
		root := t.TempDir()
		appFile(t, root, "api.go", strings.Replace(`package web
import "net/http"
func register(){http.HandleFunc("GET /empty",func(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Content-Type","application/json")
 w.WriteHeader(STATUS)
})}`, "STATUS", status, 1))
		if err := run([]string{"app", "to-rails", root, filepath.Join(t.TempDir(), "out")}); err == nil {
			t.Errorf("accepted explicit media type on %s", status)
		}
	}
}
