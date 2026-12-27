package compiler

import (
	"strings"
	"testing"
)

// Do not import a third-party package to check how the compiler handles its
// return values. Recognition depends on the full path, not a local alias.
func TestBoundedServiceCalls(t *testing.T) {
	const fixture = `package main
import ("net/http";"net";clock "time";"os";"log/slog"; repo "github.com/distribution/reference")
func main(){http.HandleFunc("GET /read",read); http.ListenAndServe(":8080",nil)}
func read(w http.ResponseWriter,r *http.Request){`
	compile := func(body string) error {
		_, err := Compile(map[string]string{"server.go": fixture + body + "}"})
		return err
	}
	for _, body := range []string{
		`if _,problem:=repo.ParseNormalizedNamed("example.test/bins"); problem!=nil {w.WriteHeader(409)}`,
		`start:=clock.Now(); _=clock.Since(start)`,
		`_,_,_ = net.SplitHostPort(r.RemoteAddr)`,
	} {
		if err := compile(body); err != nil {
			t.Errorf("rejected %s: %v", body, err)
		}
	}
	for _, body := range []string{
		`result,err:=repo.ParseNormalizedNamed("box"); if err!=nil{return}; _=result`,
		`_,err:=repo.ParseNormalizedNamed("box"); if err!=nil{_=err.Error()}`,
		`_,err:=repo.ParseNormalizedNamed("box"); _=err`,
		`stamp:=clock.Now(); _=clock.Since(stamp); _=stamp.Year()`,
		`_=clock.Since(clock.Now())`,
		`_=os.Getenv("TEST")`,
		`slog.Info("no configured handler")`,
		`_=os.Stderr`,
	} {
		if err := compile(body); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
	bad := strings.Replace(fixture, "github.com/distribution/reference", "example.test/reference", 1)
	if _, err := Compile(map[string]string{"server.go": bad + `_,e:=repo.ParseNormalizedNamed("box");if e!=nil{return}}`}); err == nil {
		t.Fatal("accepted a look-alike library")
	}
}

func TestDoNotSkipPromotedStringWrites(t *testing.T) {
	const source = `package main
import ("net/http";"io")
type Label struct{ dst http.ResponseWriter }
func (x Label) WriteString(s string)(int,error){return x.dst.Write([]byte("label "+s))}
type Envelope struct{ http.ResponseWriter; Label }
func main(){http.HandleFunc("GET /read", func(w http.ResponseWriter, r *http.Request){
 io.WriteString(Envelope{w,Label{w}},"go")
})}`
	if _, err := Compile(map[string]string{"entry.go": source}); err == nil || !strings.Contains(err.Error(), "embedded string writer") {
		t.Fatalf("unsafe promotion: %v", err)
	}
}

func TestWriterReceiverAliasesCannotBypassMethods(t *testing.T) {
	for _, pair := range [][2]string{{"Alias", "Sheet"}, {"Sheet", "Alias"}, {"Alias", "Alias"}} {
		src := `package main
import ("net/http";"io")
type Sheet struct{ http.ResponseWriter }
type Alias = Sheet
func (x *` + pair[0] + `) WriteString(s string) (int,error){ return x.Write([]byte("prefix"+s)) }
func main(){http.HandleFunc("GET /read",func(w http.ResponseWriter,r *http.Request){
 io.WriteString(&` + pair[1] + `{w},"go")
})}`
		if _, err := Compile(map[string]string{"entry.go": src}); err == nil || !strings.Contains(err.Error(), "writer type alias") {
			t.Fatalf("accepted %v: %v", pair, err)
		}
	}
}
