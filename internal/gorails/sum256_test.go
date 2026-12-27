package gorails

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestSum256ArrayValue(t *testing.T) {
	dir := t.TempDir()
	const source = `package example
import ("crypto/sha256"; "encoding/json"; "fmt"; "net/http")
func routes() http.Handler {
 m:=http.NewServeMux()
 m.HandleFunc("GET /stamp", func(w http.ResponseWriter, r *http.Request){stamp(w)})
 return m
}
func stamp(w http.ResponseWriter) {
 var a [32]byte = sha256.Sum256([]byte("x"))
 b:=a
 b[0]=0
 c:=sha256.Sum256([]byte("x"))
 d:=c
 d[0]=255
 d[0]++
 fmt.Fprintf(w,"%d %d %d %d\n",a[0],b[0],c[0],d[0])
 fmt.Fprintf(w,"%x %X %v\n",a,c,c)
 fmt.Fprintln(w,c)
 encoded,_:=json.Marshal(c)
 w.Write(encoded)
 fmt.Fprintf(w,"\n%x",sha256.Sum256(nil))
}`
	if err := os.WriteFile(filepath.Join(dir, "stamp.go"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "ruby", "-r./lib/program", "-e", `
response = ShiftedProgram::Response.new(nil, ShiftedProgram::Headers.new, StringIO.new("".b), nil)
ShiftedProgram.new.global("stamp").call(response)
print response.body.string
`)
	cmd.Dir = generatedAPI(t, dir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("generated stamp: %v\n%s", err, out)
	}
	original := sha256.Sum256([]byte("x"))
	encoded, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("%d 0 %d 0\n%x %X %v\n%v\n%s\n%x", original[0], original[0], original, original, original, original, encoded, sha256.Sum256(nil))
	if string(out) != want {
		t.Fatalf("Sum256 array differs from Go: got %q, want %q", out, want)
	}
}
