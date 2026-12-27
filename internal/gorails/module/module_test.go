package module

import (
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const modulePath = "example.org/sketch"

func write(t *testing.T, root, rel, data string) {
	t.Helper()
	filename := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func sample(t *testing.T) (string, *Module) {
	t.Helper()
	root := t.TempDir()
	write(t, root, "go.mod", `// module ignored.example
module example.org/sketch // note
go 1.26
toolchain go1.26.1
require (
    example.org/brush v1.2.3 // indirect
)
replace example.org/brush => ./local/brush
replace (
    example.org/ink v1.2.3 => example.org/other v1.2.4
    example.org/paper => ../unrelated
)
`)
	write(t, root, "cmd/api/main.go", "package main")
	m, err := Open(root, "cmd/api")
	if err != nil {
		t.Fatal(err)
	}
	return root, m
}

func TestLocalFiles(t *testing.T) {
	root, m := sample(t)
	if m.Entry() != filepath.Join(root, "cmd/api") {
		t.Fatal("wrong entry directory")
	}
	write(t, root, "internal/palette/b.go", "package colors\nfunc B(){}")
	write(t, root, "internal/palette/a.go", "package colors\n// A returns a copy.\nfunc A(n int)int{return n}")
	for _, name := range []string{"x_test.go", "_ignored.go", ".hidden.go"} {
		write(t, root, "internal/palette/"+name, "invalid")
	}
	write(t, root, "internal/palette/other.go", "//go:build linux && !linux\n\ninvalid")
	pos := token.NewFileSet()
	files, err := m.Files(pos, modulePath+"/internal/palette")
	if err != nil || len(files) != 2 {
		t.Fatalf("selected %d files: %v", len(files), err)
	}
	fn := files[0].Decls[0].(*ast.FuncDecl)
	if fn.Name.Name != "A" || fn.Doc == nil || files[1].Decls[0].(*ast.FuncDecl).Name.Name != "B" {
		t.Fatal("unexpected file order or missing comments")
	}
	obj := fn.Body.List[0].(*ast.ReturnStmt).Results[0].(*ast.Ident).Obj
	if obj == nil || obj != fn.Type.Params.List[0].Names[0].Obj || pos.PositionFor(fn.Pos(), false).Filename != "helper1.go" {
		t.Fatal("missing local binding or unexpected filename")
	}
	write(t, root, "paint.go", "package sketch")
	if _, err := m.Files(pos, modulePath); err != nil {
		t.Fatal(err)
	}
	other, err := Open(root, ".")
	if err != nil || other.Entry() != root {
		t.Fatal("missing root entry")
	}
}

func TestModuleBoundary(t *testing.T) {
	root, m := sample(t)
	for _, bad := range []string{"", "../outside", "cmd//api", "cmd/./api", "cmd/api/", "/cmd/api", "cmd/api/..", "cmd\\api", "cmd/../../x", "cmd/api@v2", "vendor/brush"} {
		imp := modulePath + "/" + bad
		_, readErr := m.Files(token.NewFileSet(), imp)
		if _, err := Open(root, bad); err == nil || !m.Local(imp) || readErr == nil {
			t.Errorf("accepted invalid path %q", bad)
		}
	}
	for _, imp := range []string{"example.org/brush", modulePath + "es", modulePath + "es/red", "net/http"} {
		if m.Local(imp) {
			t.Errorf("accepted foreign import %q", imp)
		}
	}
	write(t, root, "cmd/api/main.go", "package api")
	write(t, root, "local/internal/paint/ink.go", "package ink")
	write(t, root, "plugin/go.mod", "module example.org/other")
	write(t, root, "plugin/tools/p.go", "package tools")
	write(t, root, "worker/main.go", "package main")
	write(t, root, "mixed/a.go", "package a")
	write(t, root, "mixed/b.go", "package b")
	write(t, root, "broken/secret.go", "private bad syntax")
	if _, err := Open(root, "plugin/tools"); err == nil {
		t.Fatal("accepted entry across nested module")
	}
	for _, name := range []string{"cmd/api", "local/internal/paint", "plugin/tools", "worker", "mixed", "broken", "absent"} {
		files, err := m.Files(token.NewFileSet(), modulePath+"/"+name)
		if err != errPackage || files != nil {
			t.Errorf("expected private rejection for %s, got %v", name, err)
		}
	}
}

func TestModuleLinks(t *testing.T) {
	root, m := sample(t)
	write(t, root, "color/plain/a.go", "package plain")
	for _, name := range []string{"linked", "file/alias.go", "meta/go.mod", "nested/go.mod"} {
		destination := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(root, "go.mod")
		if name == "linked" {
			target = filepath.Join(root, "color")
		}
		if name == "file/alias.go" {
			target = filepath.Join(root, "color/plain/a.go")
		}
		if err := os.Symlink(target, destination); err != nil {
			t.Fatal(err)
		}
	}
	write(t, root, "nested/x.go", "package x")
	for _, name := range []string{"linked/plain", "file", "nested"} {
		if _, err := m.Files(token.NewFileSet(), modulePath+"/"+name); err == nil {
			t.Errorf("accepted helper symlink %s", name)
		}
		if _, err := Open(root, name); err == nil {
			t.Errorf("accepted entry symlink %s", name)
		}
	}
	if _, err := Open(filepath.Join(root, "meta"), "."); err == nil {
		t.Fatal("accepted symlinked manifest")
	}
}

func TestModuleDeclaration(t *testing.T) {
	const base = "module " + modulePath + "\ngo 1.22\n"
	for _, bad := range []string{
		"", "module net", "module ../escape", "module example.org//x",
		"module example.org/../x", "module \"example.org/x\"", "module example.org/x extra",
		base + base, base + "godebug httpmuxgo121=1", base + "go 1.27", "/*\n" + base + "*/", base + "require (", base + "replace bad",
		base + "go broken", base + "replace example.org/brush => versionless",
		base + "require example.org/external vwrong", base + "replace example.org/external =>", base + "require " + modulePath + "/x v1.2.3",
		base + "replace (\n" + modulePath + "/x => ../other\n)",
		"replace " + modulePath + " v1.2.3 => example.org/x v1.0.1\n" + base,
	} {
		if _, err := declaration(bad); err != errModule {
			t.Fatalf("accepted bad manifest %q", bad)
		}
	}
}

func TestPackageLimits(t *testing.T) {
	root, m := sample(t)
	for i := range maxFiles + 1 {
		write(t, root, fmt.Sprintf("many/a%d.go", i), "package many")
	}
	write(t, root, "large/a.go", "package large")
	if err := os.Truncate(filepath.Join(root, "large/a.go"), maxSource+1); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"many", "large"} {
		if _, err := m.Files(token.NewFileSet(), modulePath+"/"+name); err != errLimit {
			t.Fatalf("unexpected source limit result: %v", err)
		}
	}
	write(t, root, "go.mod", "module "+modulePath+"\n"+strings.Repeat(" ", maxManifest))
	if _, err := Open(root, "."); err != errModule {
		t.Fatal("accepted oversized manifest")
	}
}

func TestMuxVersion(t *testing.T) {
	const base = "module " + modulePath + "\n"
	for _, bad := range []string{"", "go 1.21.13", "go 1.9", "go 1.22\ngodebug default=go1.21", "go 1.27\ngodebug (\nhttpmuxgo121=1\n)"} {
		if _, err := declaration(base + bad); err == nil {
			t.Fatalf("accepted unverified routing defaults: %q", bad)
		}
	}
	for _, ok := range []string{"go 1.22", "go 1.23.2", "go 1.27.1"} {
		if _, err := declaration(base + ok); err != nil {
			t.Fatal(err)
		}
	}
}
