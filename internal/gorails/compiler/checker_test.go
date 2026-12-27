package compiler

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/gorails/startup"
)

func TestCheckerIsolatesDeclarations(t *testing.T) {
	const src = `package example
import web "net/http"
func init() {}
func init() {}
type Message struct { Ch chan int }
func one(msg Message) {}
func two(msg Message) {}
func valid(w web.ResponseWriter, r *web.Request) {
	n := web.StatusOK
	w.WriteHeader(n)
}
func external()
func async() { go valid(nil, nil) }
func embedded() {
	web.HandleFunc("GET /fields", func(w web.ResponseWriter, r *web.Request) { w.WriteHeader(204) })
	web.HandleFunc("GET /rows", func(w web.ResponseWriter, r *web.Request) { go w.WriteHeader(200) })
}`
	pos := token.NewFileSet()
	file, err := parser.ParseFile(pos, "private.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	check, err := Checker(pos, []*ast.File{file}, startup.Config{})
	if err != nil {
		t.Fatal(err)
	}
	functions := map[string]*ast.FuncDecl{}
	var inline []*ast.FuncDecl
	for n := range ast.Preorder(file) {
		switch fn := n.(type) {
		case *ast.FuncDecl:
			functions[fn.Name.Name] = fn
		case *ast.FuncLit:
			inline = append(inline, &ast.FuncDecl{Type: fn.Type, Body: fn.Body})
		}
	}
	// Describing the first parameter fails inside a named record. The next
	// call must still inspect the same field, even after a successful check.
	for _, name := range []string{"one", "valid", "two", "two", "valid", "init", "external", "async"} {
		err := check(functions[name])
		if name == "valid" {
			if err != nil {
				t.Fatal(err)
			}
		} else if err == nil || strings.Contains(err.Error(), "private") {
			t.Fatalf("expected isolated rejection for %s, got %v", name, err)
		}
	}
	if err := check(inline[0]); err != nil || inline[0].Name != nil {
		t.Fatalf("expected an unchanged valid literal, got %v", err)
	}
	foreign := *functions["valid"]
	for _, fn := range []*ast.FuncDecl{nil, &foreign, inline[1], {Type: inline[1].Type, Body: inline[0].Body}} {
		if err := check(fn); err == nil {
			t.Fatal("accepted an unsupported or unknown declaration")
		}
	}
	if code, err := Compile(map[string]string{"example.go": src}); err == nil || !strings.Contains(err.Error(), "package initializer") || code != "" {
		t.Fatalf("strict compiler lost initializer rejection: %v", err)
	}
}

func TestCheckerRequiresResolvedPackage(t *testing.T) {
	const src = "package example\nfunc safe() {}"
	for _, tc := range []struct {
		src   string
		mode  parser.Mode
		valid bool
	}{
		{src, 0, true},
		{src, parser.SkipObjectResolution, false},
		{src + "\nfunc safe() {}", 0, false},
	} {
		pos := token.NewFileSet()
		file, err := parser.ParseFile(pos, "", tc.src, tc.mode)
		if err != nil {
			t.Fatal(err)
		}
		check, err := Checker(pos, []*ast.File{file}, startup.Config{})
		if tc.valid {
			if err != nil || check(file.Decls[0].(*ast.FuncDecl)) != nil {
				t.Fatalf("expected isolated check without a factory: %v", err)
			}
		} else if err == nil || check != nil {
			t.Fatalf("expected invalid index, got %v", err)
		}
	}
	if code, err := Compile(map[string]string{"example.go": src}); err == nil || code != "" {
		t.Fatal("compiled a package without registrations")
	}
}
