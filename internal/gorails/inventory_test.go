package gorails

import (
	"bytes"
	"go/ast"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/gorails/compiler/model"
	"github.com/s4na/shifter/internal/gorails/module"
)

const inventoryAPI = `package main
import "net/http"
func routes() http.Handler {m:=http.NewServeMux(); m.HandleFunc("GET /tone",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(tone())});return m}
func tone() int {return 202}
`

func writeInput(t *testing.T, root, name, code string) {
	t.Helper()
	file := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestGoDeclarationInventory(t *testing.T) {
	root := t.TempDir()
	writeInput(t, root, "go.mod", "module example.test/ink\n\ngo 1.22\n")
	writeInput(t, root, "chart/chart.go", `package chart
func Double(x int) int { return x*2 }
func Unused() { select{} }`)
	writeInput(t, root, "a.go", inventoryAPI+`//line alternate.go:812
    func main(){http.ListenAndServe(":8080",routes())}`)
	writeInput(t, root, "b.go", `package main
import "example.test/ink/chart"
type Brush struct{}
type Tray struct{}
  func (*Brush) tone() int {return 7}
	func (Tray) tone() int {return 17}
   func shade(x int) int {return chart.Double(x)}`)
	writeInput(t, root, "a_test.go", "package main\nfunc ignored(){select{}}")
	writeInput(t, root, "aa.go", "//go:build ignore && !ignore\n\npackage main\nfunc ignored(){select{}}")
	src, err := module.Open(root, ".")
	if err != nil {
		t.Fatal(err)
	}
	out, got, err := Build(root, src, false)
	if err != nil {
		t.Fatal(err)
	}
	want := &Inventory{Complete: true, Functions: 4, Methods: 2, Skipped: []Skipped{
		{"function", 1, 6, 5},
		{"method", 2, 5, 3},
		{"method", 2, 6, 2},
		{"function", 2, 7, 4},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("incorrect Go declaration inventory: %+v", got)
	}
	if strings.TrimSpace(string(out["shifter-native.json"])) != `{"format":"shifter-native-v1","target":"to-rails","routes":1}` ||
		bytes.Contains(out["lib/actions.rb"], []byte("shade")) {
		t.Fatal("changed default generation")
	}

	all, got, err := Build(root, src, true)
	want.Skipped = []Skipped{}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("missing Go declarations in all-functions mode: %+v %v", got, err)
	}
	if strings.TrimSpace(string(all["shifter-native.json"])) != `{"format":"shifter-native-v1","target":"to-rails","routes":1,"all_functions":true}` {
		t.Fatal("missing all-functions manifest")
	}
	for _, name := range []string{"routes.json", "config/routes.rb", "lib/program.rb"} {
		if len(out[name]) == 0 || !bytes.Equal(out[name], all[name]) {
			t.Fatalf("changed routes in %s", name)
		}
	}
	// Exercise the synthetic lambdas and the linked helper without a listener.
	cmd := exec.Command("ruby", "-r./lib/program", "-e", `
p = ShiftedProgram.new
raise unless p.global("main").is_a?(Proc)
raise unless p.global("shade").call(6) == 12
raise unless p.typed_call("Brush", p.zero("Brush"), "tone") == 7
raise unless p.typed_call("Tray", p.zero("Tray"), "tone") == 17
raise unless p.build_mux.keys == [["GET","/tone"]]
`)
	cmd.Dir = writeAPI(t, all)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("missing generated Ruby behavior: %v %s", err, data)
	}
}

func TestAllFunctionsRejectsUnusedCode(t *testing.T) {
	for _, extra := range []string{
		"func dormant(){ select{} }",
		"type Tool struct{}; func (*Tool) dormant(){ go tone() }",
		"func dormant()",
	} {
		root := t.TempDir()
		writeInput(t, root, "app.go", inventoryAPI+extra)
		if _, got, err := Build(root, nil, false); err != nil || !got.Complete || len(got.Skipped) != 1 {
			t.Fatalf("missing unused declaration: %+v %v", got, err)
		}
		if files, _, err := Build(root, nil, true); err == nil || files != nil {
			t.Fatal("accepted unsupported unused declaration")
		}
	}
}

func TestGoInventoryRequiresEveryKey(t *testing.T) {
	a := declaration{key: model.Key{Name: "tone"}}
	b := declaration{key: model.Key{Owner: "Brush", Name: "tone"}}
	index := map[model.Key]*ast.FuncDecl{a.key: {}, b.key: {}}
	for _, selected := range [][]declaration{nil, {a}, {b}, {a, a}, {a, b, b}} {
		if complete(selected, index) {
			t.Fatal("accepted incomplete Go inventory")
		}
	}
	if complete(nil, nil) {
		t.Fatal("accepted empty Go inventory")
	}
}
