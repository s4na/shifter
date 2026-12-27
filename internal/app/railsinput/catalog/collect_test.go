package catalog

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/routes"
)

func TestCatalogKeepsOnlyUnambiguousTemplates(t *testing.T) {
	root := t.TempDir()
	r := routes.Report{Routes: []routes.Route{{Method: "GET", Target: "items#index"}}}
	plain, err := Collect(root, r)
	if err != nil || plain.Templates != nil || len(plain.Routes.Routes) != 1 {
		t.Fatal(plain, err)
	}
	path := filepath.Join(root, "app", "views", "items")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index.json.jbuilder", "show.json.jbuilder", "show.fr.json.erb"} {
		if err := os.WriteFile(filepath.Join(path, name), []byte("json.id @item.id"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Collect(root, r)
	if err != nil || got.Templates == nil || len(got.Templates.Views) != 1 || got.Templates.Views["items/index.json.jbuilder"].Op != "object" {
		t.Fatal(got.Templates, err)
	}
}
