package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func moduleTree(t *testing.T, extra string) string {
	t.Helper()
	root := t.TempDir()
	for name, data := range map[string]string{
		"go.mod": "module palette.example/studio\ngo 1.22\n",
		"cmd/paint/api.go": `package paint
import (
 "net/http"
 a "palette.example/studio/labels"
 "palette.example/studio/keys"
)
func routes() http.Handler {
 mux:=http.NewServeMux()
 mux.HandleFunc("GET /colors", colors)
 return mux
}
func colors(w http.ResponseWriter,r *http.Request){
 w.Write([]byte(a.Decode("a%2Bb+c") + "|" + keys.Decode("a%2Bb+c") + "|" + a.Decode("%zz")))
}`,
		"labels/read.go": `package labels
import query "net/url"
func Decode(s string) string {
 x, err:=query.QueryUnescape(s)
 if err!=nil{return s}
 return x
}
func unrelated(){panic("unused")}
` + extra,
		"keys/read.go": `package keys
import "net/url"
func Decode(s string) string {
 x, err:=url.PathUnescape(s)
 if err!=nil{return s}
 return x
}`,
	} {
		full := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestLocalHelperServer(t *testing.T) {
	root := moduleTree(t, "")
	out := filepath.Join(t.TempDir(), "app")
	if err := run([]string{"native", "to-rails", filepath.Join(root, "cmd/paint"), out}); err == nil {
		t.Fatal("read outside the selected package without a module")
	}
	var report bytes.Buffer
	if err := nativeCommand([]string{"--audit", "--package", "cmd/paint", "to-rails", root}, &report); err != nil || !strings.Contains(report.String(), `"result":"generated"`) {
		t.Fatal("module audit", err, report.String())
	}
	if err := run([]string{"native", "--package", "cmd/paint", "to-rails", root, out}); err != nil {
		t.Fatal(err)
	}
	code, err := os.ReadFile(filepath.Join(out, "lib", "actions.rb"))
	if err != nil || bytes.Count(code, []byte(`register("", "@helper`)) != 2 || bytes.Contains(code, []byte("unrelated")) {
		t.Fatal("incorrect helper selection")
	}
	cmd := exec.CommandContext(t.Context(), "ruby", "-r./lib/program", "-e", `
w=ShiftedProgram::Response.new(nil, ShiftedProgram::Headers.new, StringIO.new("".b), nil)
ShiftedProgram.new.global("colors").call(w, nil)
print w.body.string
`)
	cmd.Dir = out
	data, err := cmd.CombinedOutput()
	if err != nil || string(data) != "a+b c|a+b+c|%zz" {
		t.Fatalf("wrong helper result: %q, %v", data, err)
	}
}

func TestLocalHelperInitialization(t *testing.T) {
	root := moduleTree(t, `func init(){panic("private")}`)
	out := filepath.Join(t.TempDir(), "app")
	if err := run([]string{"native", "--package", "cmd/paint", "to-rails", root, out}); err == nil {
		t.Fatal("ignored imported init")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("wrote partial server")
	}
	var report bytes.Buffer
	err := nativeCommand([]string{"--audit", "--package", "cmd/paint", "to-rails", root}, &report)
	var r struct {
		Result  string
		Issues  int   `json:"dependency_issues"`
		Helpers int   `json:"helpers_checked"`
		Pending []int `json:"unchecked_routes"`
	}
	if err == nil || json.Unmarshal(report.Bytes(), &r) != nil || r.Result != "blocked" || r.Issues != 1 || r.Helpers != 2 || len(r.Pending) != 1 || strings.Contains(report.String(), "private") {
		t.Fatalf("lost dependency failure: %s", report.String())
	}
}

func TestLocalHelperArguments(t *testing.T) {
	for _, args := range [][]string{{"--package"}, {"--package", "", "to-rails", "."}, {"--package", "cmd/paint", "to-go", "."}, {"--package", "../paint", "to-rails", "."}, {"--production", "--package", "cmd/paint", "to-rails", "."}} {
		var output bytes.Buffer
		if err := nativeCommand(append([]string{"--audit"}, args...), &output); err == nil || output.Len() != 0 {
			t.Fatalf("accepted bad arguments: %q", args)
		}
	}
}

func TestUnreadableLocalImport(t *testing.T) {
	root := moduleTree(t, "")
	entry := filepath.Join(root, "cmd", "paint", "extra.go")
	if err := os.WriteFile(entry, []byte(`package paint
import _ "palette.example/studio/extra+"`), 0600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "app")
	err := run([]string{"native", "--package", "cmd/paint", "to-rails", root, out})
	if err == nil {
		t.Fatal("ignored an unreadable local dependency")
	}
}

func TestEntryInitializers(t *testing.T) {
	for _, extra := range []string{
		"package paint\nimport a \"palette.example/studio/labels\"\nvar _ = a.Decode(\"init\")",
		"//go:debug httpmuxgo121=1\npackage paint",
	} {
		root := moduleTree(t, "")
		file := filepath.Join(root, "cmd", "paint", "extra.go")
		if err := os.WriteFile(file, []byte(extra), 0600); err != nil {
			t.Fatal(err)
		}
		if err := run([]string{"native", "--package", "cmd/paint", "to-rails", root, filepath.Join(t.TempDir(), "out")}); err == nil {
			t.Fatal("ignored entry startup")
		}
	}
}
