package assets_test

import (
	"fmt"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/gorails/assets"
	"github.com/s4na/shifter/internal/source"
)

const declaration = `package example
import archive "embed"
//go:embed cards/*
var notes archive.FS
`

func write(t *testing.T, root, name, body string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func load(t *testing.T, root, src string) (map[string]assets.Bundle, error) {
	t.Helper()
	write(t, root, "example.go", src)
	pos := token.NewFileSet()
	files, err := source.GoFilesWithComments(root, pos)
	if err != nil {
		t.Fatal(err)
	}
	return assets.Load(root, files, pos)
}

func reject(t *testing.T, root, src string) {
	t.Helper()
	if got, err := load(t, root, src); err == nil || got != nil {
		t.Fatal("accepted unsupported embedded templates")
	}
}

func TestLoad(t *testing.T) {
	root := t.TempDir()
	write(t, root, "cards/blue.txt", "青  {{- .Hue -}} \n{{ .Label }}!\n")
	write(t, root, "cards/red.txt", "plain")
	write(t, root, "more.go", `package example
import "embed"
//go:embed posters/*
var prints embed.FS`)
	write(t, root, "posters/check", "ok")
	got, err := load(t, root, declaration)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]assets.Bundle{
		"notes": {Pattern: "cards/*", Templates: map[string][]assets.Part{
			"blue.txt": {{Text: "青"}, {Field: "Hue"}, {Field: "Label"}, {Text: "!\n"}},
			"red.txt":  {{Text: "plain"}},
		}},
		"prints": {Pattern: "posters/*", Templates: map[string][]assets.Part{"check": {{Text: "ok"}}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected bundle: %#v", got)
	}
}

func TestOnlyBuildableDirectives(t *testing.T) {
	root := t.TempDir()
	write(t, root, "more_test.go", declaration)
	write(t, root, "excluded.go", "//go:build ignore\n\n"+declaration)
	got, err := load(t, root, `package example
const example = "//go:embed cards/*"
`)
	if err != nil || got != nil {
		t.Fatalf("unexpected embed: %v, %v", got, err)
	}
}

func TestDeclaration(t *testing.T) {
	root := t.TempDir()
	write(t, root, "cards/notice", "ok")
	for _, tc := range []struct{ before, after string }{
		{`"embed"`, `"example.test/embed"`},
		{`"embed"`, `"embed"
import archive "example.test/store"`},
		{"archive.FS", "other.FS"},
		{"archive.FS", "archive.Stream"},
		{"archive.FS", "string"},
		{"notes", "a, b"},
		{"notes", "_"},
		{"var notes", "var notes ="},
		{"var notes", "func f() {}\nvar notes"},
		{"var notes", "//go:embed cards/*\nvar notes"},
		{"cards/*", "cards/* cards/*"},
		{"cards/*", "cards/notice"},
		{"cards/*", "./cards/*"},
		{"cards/*", "cards/../cards/*"},
		{"cards/*", "cards\\*"},
		{"cards/*", "*/*"},
	} {
		t.Run(tc.after, func(t *testing.T) {
			reject(t, root, strings.Replace(declaration, tc.before, tc.after, 1))
		})
	}
}

func TestUnsupportedTemplate(t *testing.T) {
	root := t.TempDir()
	for _, body := range []string{
		"\x00", "\xff", "{{", "{{.}}", "{{.private}}", "{{.A.B}}", "{{.A .B}}",
		"{{.A | .B}}", "{{.A ( .B )}}", "{{.A | printf}}", "{{ $x := .A }}",
		"{{if .A}}{{.B}}{{end}}", `{{define "body"}}ok{{end}}`, "{{/* omitted */}}",
	} {
		write(t, root, "cards/notice", body)
		if got, err := load(t, root, declaration); err == nil || got != nil {
			t.Errorf("accepted %q", body)
		}
	}
}

func TestDirectoryBoundaries(t *testing.T) {
	for _, name := range []string{"go.mod", "subdir/note", ".hidden", "bad*name"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "cards/"+name, "ok")
			reject(t, root, declaration)
		})
	}
	for _, link := range []string{"cards", "cards/notice"} {
		t.Run(link, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "other/notice", "ok")
			target := "other"
			if link != "cards" {
				write(t, root, "cards/plain", "ok")
				target = "../other/notice"
			}
			if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
				t.Fatal(err)
			}
			reject(t, root, declaration)
		})
	}
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "cards"), 0700); err != nil {
		t.Fatal(err)
	}
	reject(t, root, declaration)
}

func TestSharedBudget(t *testing.T) {
	const src = declaration + "//go:embed posters/*\nvar prints archive.FS\n"
	t.Run("bytes", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "cards/a", strings.Repeat("!", 1<<20))
		if _, err := load(t, root, declaration); err != nil {
			t.Fatal(err)
		}
		write(t, root, "posters/b", "!")
		reject(t, root, src)
	})
	t.Run("files", func(t *testing.T) {
		root := t.TempDir()
		for i := range 128 {
			write(t, root, fmt.Sprintf("cards/f%d", i), "")
		}
		if _, err := load(t, root, declaration); err != nil {
			t.Fatal(err)
		}
		write(t, root, "posters/extra", "")
		reject(t, root, src)
	})
}
