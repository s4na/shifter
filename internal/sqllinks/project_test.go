package sqllinks_test

import (
	"path/filepath"
	"strings"
	"testing"

	generator "github.com/s4na/shifter/internal/project"
	"github.com/s4na/shifter/internal/sqllinks"
)

func TestProjectRequiresExplicitSQLPackage(t *testing.T) {
	root := t.TempDir()
	put(t, root, "go.mod", []byte("module example.invalid/desk\n"))
	put(t, root, "web/handlers.go", []byte(handlers))
	put(t, root, "inventory/db.go", []byte(storage))
	opts := generator.Options{Direction: "to-rails", Root: filepath.Join(root, "web")}
	build := func() (*generator.Project, map[string][]byte) {
		t.Helper()
		p, err := generator.Inspect(opts)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Application.Endpoints) != 0 || len(p.Application.Routes) != 3 {
			t.Fatal(p.Application)
		}
		if _, err := p.Generate(false); err == nil {
			t.Fatal("expected strict rejection")
		}
		files, err := p.Generate(true)
		if err != nil {
			t.Fatal(err)
		}
		return p, files
	}
	p, _ := build()
	if _, exists := p.Parts["sql_links"]; exists {
		t.Fatal("implicit storage selection")
	}
	opts.SQLRoot = filepath.Join(root, "inventory")
	p, files := build()
	if p.Parts["sql_links"].Converted != 1 || files["parts/sql_links/reads.rb"] == nil {
		t.Fatal(p.Parts["sql_links"])
	}
	testProject(t, files)

	// Keep the call sites for manual review when the storage method
	// contains extra work. Do not emit an empty or partial adapter.
	src := strings.Replace(storage, "var title string", "check(ctx);var title string", 1)
	put(t, root, "inventory/db.go", []byte(src))
	p, files = build()
	links := p.Parts["sql_links"]
	if links.Converted != 0 || files["parts/sql_links/reads.rb"] != nil || len(links.Report.(sqllinks.Report).Links) != 3 {
		t.Fatal(links)
	}
}

func testProject(t *testing.T, files map[string][]byte) {
	t.Helper()
	dir := t.TempDir()
	for name, data := range files {
		put(t, dir, name, data)
	}
	const ruby = `
require_relative "parts"
plan = JSON.parse(File.read("shifter-project.json")).dig("parts", "flows", "report", "flows").first
`
	exerciseRead(t, dir, ruby)
}
