package helper

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func parse(t *testing.T, bodies ...string) []*ast.File {
	t.Helper()
	pos := token.NewFileSet()
	var files []*ast.File
	for _, body := range bodies {
		f, err := parser.ParseFile(pos, "", "package pigment\n"+body, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	return files
}

func TestSelect(t *testing.T) {
	files := parse(t, "const Spare = 8", `
import (
	q "net/url"
	"strings"
)
func Shade(names []string, fallback map[string]string) (string, error) {
	for _, name := range names {
		short := strings.TrimSpace(name)
		if short != "" {
			return q.QueryUnescape(short)
		}
	}
	return fallback["soft"], nil
}
`)
	file, fn, err := Select(files, "Shade")
	if err != nil || file != files[1] || fn != file.Decls[1] || !SafeInitialization(files) {
		t.Fatal("expected the original named declaration and file")
	}
	for _, body := range []string{
		"func Shade(n int) int { var step int = 4; step++; n = n + step; return n }",
		"func Shade(n [3]byte) bool { return len(n) == 3 }",
		"func Shade(items []int) (size int) { size = len(items); return }",
		`import s "slices"; func Shade(n byte) bool { return s.Contains([]byte{2,3}, n) }`,
	} {
		if _, _, err := Select(parse(t, body), "Shade"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRejectDependencies(t *testing.T) {
	for _, tc := range []struct {
		name, body, sibling string
	}{
		{"missing", "", ""},
		{"method", "type M int; func(M) Shade() {}", ""},
		{"generic", "func Shade[T any](value T) {}", ""},
		{"declaration", "func Shade()", ""},
		{"duplicate", "func Shade() {}", "func Shade() {}"},
		{"package_variable", "var private int; func Shade() int{return private}", ""},
		{"sibling_variable", "func Shade() int{return private}", "var private int"},
		{"sibling_map_key", "func Shade() map[int]int{return map[int]int{private:1}}", "const private=1"},
		{"sibling_function", "func Shade() int{return private()}", "func private() int{return 1}"},
		{"recursive", "func Shade() int{return Shade()}", ""},
		{"shadowed_builtin", "func Shade(s string) int{return len(s)}", "func len(string) int{return 7}"},
		{"shadowed_type", "func Shade(s int) int{return s}", "type int string"},
		{"shadowed_literal", "func Shade() bool{return true}", "const true = false"},
		{"sibling_type", "func Shade(n private) {}", "type private int"},
		{"dot", `import . "strings"; func Shade() {}`, ""},
		{"path", `import "example.org/private/strings"; func Shade() string{return strings.ToUpper("")}`, ""},
		{"alias", `import strings "example.org/private"; func Shade() string{return strings.ToUpper("")}`, ""},
		{"local_qualifier", `import q "net/url"; func Shade(q any){q.PathEscape("")}`, ""},
		{"hidden_qualifier", `import q "net/url"; func Shade(){q.PathEscape("")}`, "var q string"},
		{"registration", `import web "net/http"; func Shade(){web.HandleFunc("/", nil)}`, ""},
		{"callback", "func Shade(f func()){f()}", ""},
		{"element", "func Shade(x []byte) { x[0]=1 }", ""},
		{"slice_alias", "func Shade(x []byte) { a:=x; a[0]++ }", ""},
		{"pointer", "func Shade(x *int){ *x = 1 }", ""},
		{"range", "func Shade(x *int, ys []int) { for *x = range ys {} }", ""},
		{"copy", "func Shade(x []byte) { copy(x, x[1:]) }", ""},
		{"append", "func Shade(x []byte) { _=append(x, 1) }", ""},
		{"delete", "func Shade(x map[int]int) { delete(x, 1) }", ""},
		{"write", `import f "fmt"; func Shade(){f.Println(1)}`, ""},
		{"mutate", `import "slices"; func Shade(x []byte){slices.Sort(x)}`, ""},
		{"decode", `import j "encoding/json"; func Shade(x []byte, n *int){ j.Unmarshal(x,n) }`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, fn, err := Select(parse(t, tc.body, tc.sibling), "Shade")
			if err == nil || f != nil || fn != nil {
				t.Fatal("accepted an unverified helper")
			}
			if strings.Contains(err.Error(), "Shade") || strings.Contains(err.Error(), "private") {
				t.Fatal("reported a source name")
			}
		})
	}
}

func TestRequireBindings(t *testing.T) {
	if _, _, err := Select(parse(t, "func shade() {}"), "shade"); err == nil {
		t.Fatal("accepted an unexported helper")
	}
	f, err := parser.ParseFile(token.NewFileSet(), "", "package pigment; func Shade() {}", parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Select([]*ast.File{f}, "Shade"); err == nil {
		t.Fatal("accepted an unresolved file")
	}
}

func TestInitialization(t *testing.T) {
	const decl = "func Shade(n int) int{return n+1}"
	if !SafeInitialization(parse(t, decl, "var spare int; const size=7")) || SafeInitialization(nil) {
		t.Fatal("unexpected initialization verdict")
	}
	for _, tc := range []struct{ name, body string }{
		{"package", "func init(){}"},
		{"value", "var private = 42"},
		{"discard", "var _ = Shade(42)"},
		{"group", "var (n int; m = Shade(1))"},
		{"blank", `import _ "fmt"`},
		{"dot", `import . "strings"`},
		{"external", `import q "example.org/pigment"`},
		{"unknown", `import "local/pigment"`},
		{"unsafe", `import "unsafe"`},
		{"embedded", "//go:embed colors.txt\nvar raw string"},
		{"link", "//go:linkname shade\nfunc shade()"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := parse(t, decl, tc.body)
			if _, _, err := Select(files, "Shade"); err != nil {
				t.Fatal("lost independent diagnostics")
			}
			if SafeInitialization(files) {
				t.Fatal("accepted unverified package initialization")
			}
		})
	}
}
