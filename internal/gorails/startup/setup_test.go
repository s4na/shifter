package startup_test

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/gorails/startup"
)

func prepare(t *testing.T, src string) (startup.Config, string, string, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "cards"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cards", "blue"), []byte("Sky"), 0600); err != nil {
		t.Fatal(err)
	}
	pos := token.NewFileSet()
	file, err := parser.ParseFile(pos, "example.go", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	files := []*ast.File{file}
	info := types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Error: func(error) {}} // Resolve local names without importing packages.
	conf.Check("input", pos, files, &info)
	render := func() string {
		var buf bytes.Buffer
		for _, d := range file.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.Name == "main" {
				if err := format.Node(&buf, token.NewFileSet(), fn.Body); err != nil {
					t.Fatal(err)
				}
			}
		}
		return buf.String()
	}
	before := render()
	config, err := startup.Prepare(dir, files, pos, &info)
	return config, before, render(), err
}

const embedded = `package main
import (
 archive "embed"
 paper "text/template"
)
//go:embed cards/*
var deck archive.FS
func main() {
 booklet, problem := paper.ParseFS(deck, "cards/*")
 if problem != nil { panic(problem) }
 _ = booklet
 return
}`

func TestCheckedParse(t *testing.T) {
	cfg, _, after, err := prepare(t, embedded+"\nfunc other(deck string) { _ = deck }")
	if err != nil {
		t.Fatal(err)
	}
	parts := cfg.Bundle.Templates["blue"]
	if cfg.Prefix != 1 || cfg.Logging || cfg.Bundle.Pattern != "cards/*" || len(parts) != 1 || parts[0].Text != "Sky" {
		t.Fatalf("unexpected setup: %+v", cfg)
	}
	if after != `{
	booklet, problem := paper.ParseFS(deck, "cards/*")
	_ = booklet
	return
}` {
		t.Fatal(after)
	}
}

func TestUnverifiedParse(t *testing.T) {
	for _, tc := range []struct{ name, from, to string }{
		{"mismatched pattern", `"cards/*"`, `"cards/blue"`},
		{"dynamic pattern", `"cards/*"`, `pattern()`},
		{"other parser", `"text/template"`, `"html/template"`},
		{"extra reference", "_ = booklet", "_ = booklet; _ = deck"},
		{"other function", "func main", "func copyDeck() { _ = deck }\nfunc main"},
		{"missing main", "func main", "func display"},
		{"duplicate main", "func main", "func main() {}\nfunc main"},
		{"shadowed panic", "func main", "func panic(x error) {}\nfunc main"},
		{"shadowed nil", "func main", "var nil error\nfunc main"},
		{"wrong condition", "problem !=", "problem =="},
		{"guard effect", "if problem", "if touch(); problem"},
		{"extra effect", "panic(problem)", "touch(); panic(problem)"},
		{"alternative", "panic(problem) }", "panic(problem) } else { touch() }"},
		{"other panic", "panic(problem)", "panic(booklet)"},
		{"invalid panic", "panic(problem)", "panic(problem...)"},
		{"different stop", "panic(problem)", "return"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, _, err := prepare(t, strings.Replace(embedded, tc.from, tc.to, 1)); err == nil {
				t.Fatal("accepted unverified template setup")
			}
		})
	}
}

const logger = `package main
import (
 trace "log/slog"
 sys "os"
)
func main() {
 trace.SetDefault(trace.New(trace.NewJSONHandler(sys.Stderr, nil)))
 return
}`

func TestLogger(t *testing.T) {
	for _, tc := range []struct{ name, from, to string }{
		{"stderr", "", ""},
		{"other output", "Stderr", "Stdout"},
		{"other handler", "NewJSONHandler", "NewTextHandler"},
		{"handler options", "nil", "&trace.HandlerOptions{}"},
		{"shadowed nil", "func main", "var nil *trace.HandlerOptions\nfunc main"},
		{"other import", `"log/slog"`, `"example.test/slog"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, before, after, err := prepare(t, strings.Replace(logger, tc.from, tc.to, 1))
			prefix := 0
			if tc.from == "" {
				prefix = 1
			}
			if err != nil || before != after || cfg.Logging != (prefix == 1) || cfg.Prefix != prefix {
				t.Fatalf("unexpected logger setup: %+v, %s, %v", cfg, after, err)
			}
		})
	}
}

const listener = `package main
import (
 sys "os"
 web "net/http"
 report "log"
)
func main() {
 board := web.NewServeMux()
 socket := sys.Getenv("EXAMPLE_BIND")
 if socket == "" { socket = "3921" }
 report.Fatal(web.ListenAndServe(":"+socket, board))
}`

func TestLocalListener(t *testing.T) {
	t.Setenv("EXAMPLE_BIND", "6217")
	_, _, after, err := prepare(t, listener)
	if err != nil || after != `{
	board := web.NewServeMux()
	report.Fatal(web.ListenAndServe(":3921", board))
}` {
		t.Fatalf("unexpected listener: %s, %v", after, err)
	}
}

func TestLeaveOtherStatementsIntact(t *testing.T) {
	for _, tc := range []struct{ name, from, to string }{
		{"extra use", ", board)", ", route(socket, board))"},
		{"other address", `":"+`, `"localhost:"+`},
		{"other key", `"EXAMPLE_BIND"`, "key()"},
		{"other source", `"os"`, `"example.test/os"`},
		{"shadowed import", "socket :=", "sys := newConfig(); socket :="},
		{"other listener", `"net/http"`, `"example.test/http"`},
		{"other wrapper", "report.Fatal", "report.Print"},
		{"other port", "3921", "65536"},
		{"other condition", "socket ==", "socket !="},
		{"shadowed port", "socket = ", "socket := "},
		{"additional effect", "socket = ", "touch(); socket = "},
		{"extra branch", `"3921" }`, `"3921" } else { touch() }`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, before, after, err := prepare(t, strings.Replace(listener, tc.from, tc.to, 1))
			if err != nil || after != before {
				t.Fatalf("changed unverified listener: %s, %v", after, err)
			}
		})
	}
}
