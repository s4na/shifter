package project_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/project"
)

func TestProjectDoesNotTreatMissingLayersAsConverted(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "web.go"), []byte(`package web
import "net/http"
func checked(w http.ResponseWriter,r *http.Request){ check(r);w.WriteHeader(status(r)) }
func register(){http.HandleFunc("GET /tags",checked)}`), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := project.Inspect(project.Options{Direction: "to-rails", Root: dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Application.Endpoints) != 0 || len(p.Application.Routes) != 1 {
		t.Fatal(p.Application)
	}
	if _, found := p.Parts["records"]; found || p.Parts["queries"].Converted != 0 {
		t.Fatal(p.Parts)
	}
	if _, err := p.Generate(false); err == nil {
		t.Fatal("accepted incomplete app")
	}
	files, err := p.Generate(true)
	if err != nil || files["parts.rb"] != nil || len(files["config/handlers.rb"]) == 0 {
		t.Fatal(err)
	}
	if _, ok := files["shifter.json"]; ok {
		t.Fatal("unexpected round-trip manifest")
	}
}

func TestLibrariesWithNoUsableStatementStillRequireReview(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "server.go"), []byte(`package web
import("net/http";"database/sql")
func ready(w http.ResponseWriter, _ *http.Request){w.WriteHeader(204)}
func register(){http.HandleFunc("GET /ready",ready)}
func update(db *sql.DB,q string){db.Exec(q)}`), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := project.Inspect(project.Options{Direction: "to-rails", Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Application.Endpoints) != 1 || len(p.Application.Issues) != 0 || p.Parts["mutations"].Issues == 0 {
		t.Fatal(p)
	}
	if _, err := p.Generate(false); err == nil {
		t.Fatal("silently skipped an issue")
	}
	files, err := p.Generate(true)
	if err != nil || !bytes.Contains(files["shifter-project.json"], []byte(`"mutations"`)) || files["config/handlers.rb"] != nil {
		t.Fatal(err)
	}
}

func TestExplicitSchemaMustBeRegular(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "web.go"), []byte("package web"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "schema.sql")
	if err := os.Symlink("web.go", link); err != nil {
		t.Skip(err)
	}
	if _, err := project.Inspect(project.Options{Root: root, Direction: "to-rails", Schema: link}); err == nil {
		t.Fatal("followed symlink")
	}
}
