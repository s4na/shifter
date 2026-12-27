package gorails

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The input and output load the same synthetic data in separate databases.
// Neither process runs in a real application directory.
func TestNativeRails(t *testing.T) {
	const fixture = "../../testdata/native-go"
	dest := generatedAPI(t, fixture)
	script, err := filepath.Abs("testdata/check.rb")
	if err != nil {
		t.Fatal(err)
	}
	goTest := exec.Command("go", "test", "-mod=readonly", "-count=1", ".")
	goTest.Dir = fixture
	railsTest := exec.Command("ruby", script)
	railsTest.Dir = dest
	for _, test := range []*exec.Cmd{goTest, railsTest} {
		test.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off")
		if data, err := test.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", test.Path, err, data)
		}
	}
}

func TestRejectAmbiguousFactories(t *testing.T) {
	for _, body := range []string{
		`seed(); m.HandleFunc("GET /ink",ink);return m`,
		`m.HandleFunc("GET /ink",ink);return m}
 func main(){http.ListenAndServe(":8000",middleware(routes()))`,
		`m.HandleFunc("GET /ink",wrap(ink));return m}
 func wrap(next http.HandlerFunc)http.HandlerFunc{start();return func(w http.ResponseWriter,r *http.Request){next(w,r)}`,
		`if enabled(){m.HandleFunc("GET /ink",ink)}; return m`,
		`m.HandleFunc("GET /ink",ink);return middleware(m)`,
		`m.HandleFunc("GET /ink",ink);return m}
 func second()http.Handler{m:=http.NewServeMux();m.HandleFunc("GET /red",ink);return m`,
		`m.HandleFunc("GET /ink",ink);return m}
 func init(){panic("never run")`,
		`m.HandleFunc("GET /ink/{key}",ink);m.HandleFunc("GET /ink/red",ink);return m`,
	} {
		root := t.TempDir()
		source := `package example
 import "net/http"
 func ink(w http.ResponseWriter,r *http.Request){w.WriteHeader(200)}
 func routes()http.Handler{m:=http.NewServeMux();` + body + `}`
		if err := os.WriteFile(filepath.Join(root, "api.go"), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Generate(root); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}

func generatedAPI(t *testing.T, fixture string) string {
	t.Helper()
	files, err := Generate(fixture)
	if err != nil {
		t.Fatal(err)
	}
	return writeAPI(t, files)
}

func writeAPI(t *testing.T, files map[string][]byte) string {
	t.Helper()
	dest := t.TempDir()
	for file, data := range files {
		name := filepath.Join(dest, file)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dest
}
