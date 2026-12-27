package router

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/s4na/shifter/internal/routes"
)

func saveRouter(t *testing.T, files map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	for name, data := range files {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func railsFixture(t *testing.T, source string) string {
	t.Helper()
	return saveRouter(t, map[string][]byte{"config/routes.rb": []byte(source)})
}

func TestRouterRoundTrip(t *testing.T) {
	for _, tc := range []struct{ first, second, file, source string }{
		{"to-go", "to-rails", "config/routes.rb", `Rails.application.routes.draw do
  get "lanes/open", to: "lanes#open"
  get "lanes/:slug", to: "lanes#show", defaults: { format: :json, region: "west" }
  post ENV.fetch("OTHER"), to: "lanes#create"
end`},
		{"to-rails", "to-go", "router.go", `package api
func Register(m *Mux) {
  m.HandleFunc("GET /{$}", home)
  m.HandleFunc("PATCH /images/{name...}", guard(save))
  m.HandleFunc(dynamicPath, dynamic)
}`},
	} {
		t.Run(tc.first, func(t *testing.T) {
			// Handwritten applications can have their own routes.json.
			root := saveRouter(t, map[string][]byte{tc.file: []byte(tc.source), "routes.json": []byte("{}")})
			first, err := Inspect(tc.first, root, "")
			if err != nil || len(first.Routes) != 2 || len(first.Issues) != 1 {
				t.Fatal(err, first)
			}
			var generated map[string][]byte
			for i, direction := range []string{tc.first, tc.second, tc.first} {
				report, err := Inspect(direction, root, "")
				if err != nil || !reflect.DeepEqual(first, report) {
					t.Fatal(err, report)
				}
				if _, err := Generate(direction, report, false); err == nil {
					t.Fatal("lost partial flag requirement")
				}
				files, err := Generate(direction, report, true)
				if err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					generated = files
				}
				if i == 2 && !reflect.DeepEqual(generated, files) {
					t.Fatal("repeated output differs")
				}
				root = saveRouter(t, files)
			}
		})
	}
}

func TestRejectStaleOrMixedRouter(t *testing.T) {
	r := routes.Report{Routes: []routes.Route{{Method: "GET", Path: "/bands/:slug", Target: "band", File: "api.go", Line: 7}}, Issues: []routes.Issue{{File: "api.go", Line: 6, Reason: "unknown condition"}}}
	const source = "config/routes.rb"
	for _, name := range []string{"code", "removed issue", "duplicate key", "old format", "extra", "link", "missing report", "wrong direction"} {
		t.Run(name, func(t *testing.T) {
			files, err := Generate("to-rails", r, true)
			if err != nil {
				t.Fatal(err)
			}
			direction := "to-go"
			switch name {
			case "code":
				files[source] = bytes.Replace(files[source], []byte("/bands/"), []byte("/other/"), 1)
			case "removed issue":
				clean, err := Generate("to-rails", routes.Report{Routes: r.Routes}, false)
				if err != nil {
					t.Fatal(err)
				}
				files["routes.json"] = clean["routes.json"]
			case "duplicate key":
				files["routes.json"] = bytes.Replace(files["routes.json"], []byte(`"method":`), []byte(`"method": "PUT", "method":`), 1)
			case "old format":
				files["routes.json"] = []byte(`{"routes":[],"issues":[]}`)
			case "extra":
				files["config/other.rb"] = nil
			case "missing report":
				delete(files, "routes.json")
			case "wrong direction":
				direction = "to-rails"
			}
			root := saveRouter(t, files)
			if name == "link" {
				path := filepath.Join(root, source)
				outside := filepath.Join(t.TempDir(), "routes.rb")
				if err := os.Rename(path, outside); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, path); err != nil {
					t.Fatal(err)
				}
			}
			if got, err := Inspect(direction, root, ""); err == nil {
				t.Fatalf("accepted altered files: %+v", got)
			}
		})
	}
}

func TestValidateRouterBeforeEmission(t *testing.T) {
	for _, bad := range []routes.Route{
		{Method: "GET", Path: "/bins", Target: "bins#show", File: "config/routes.rb", Line: 1, PathStyle: routes.RailsFormat, Extension: "json|html"},
		{Method: "GET", Path: "/bins", Target: "bins#show", File: "config/routes.rb", Line: 1, PathStyle: routes.GoSegment, Extension: "json"},
		{Method: "GET; abort", Path: "/test", Target: "show", File: "web.go", Line: 8},
		{Method: "GET", Path: "/:value;abort", Target: "show", File: "web.go", Line: 8},
		{Method: "GET", Path: "/test", Target: "show", Action: "read\n", File: "web.go", Line: 8},
		{Method: "GET", Path: "/test", Target: "show", File: "../web.go", Line: 8},
		{Method: "GET", Path: "/test", Target: "show", File: "web.go", Line: 0},
		{Method: "GET", Path: "/test", Target: "show", File: "web.go", Line: 1, PathStyle: "bad"},
		{Method: "GET", Path: "/:format", Target: "show", File: "config/routes.rb", Line: 1, PathStyle: routes.RailsFormat},
	} {
		if _, err := Generate("to-rails", routes.Report{Routes: []routes.Route{bad}}, false); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

func TestValidateDefaultsBeforeEmission(t *testing.T) {
	for _, defaults := range []map[string]routes.Default{
		{"controller": {Value: "override"}},
		{"action": {Value: "run"}},
		{"key; abort": {Value: "value"}},
		{"edition": {Value: "one; abort", Symbol: true}},
		{"label": {Value: "line\nbreak"}},
	} {
		r := routes.Route{Method: "GET", Path: "/", Target: "items#index", File: "config/routes.rb", Line: 1, Defaults: defaults}
		for _, direction := range []string{"to-go", "to-rails"} {
			if _, err := Generate(direction, routes.Report{Routes: []routes.Route{r}}, false); err == nil {
				t.Fatalf("accepted %+v", defaults)
			}
		}
	}
}

func TestRejectUntrustedExtensionLists(t *testing.T) {
	for _, bad := range [][]string{
		{}, {"one"}, {"one", "one"}, {"yes", ""}, {"yes", "a|b"}, {"yes", "a/b"},
		{"yes", "#{raise}"}, {"yes", ".*"}, {"yes", "a\nb"}, {"yes", "友"},
	} {
		r := routes.Route{Method: "GET", Path: "/sample", Target: "notes#index", File: "config/routes.rb", Line: 4, PathStyle: routes.RailsFormat, Extensions: bad}
		for _, direction := range []string{"to-rails", "to-go"} {
			if _, err := Generate(direction, routes.Report{Routes: []routes.Route{r}}, false); err == nil {
				t.Fatalf("%s accepted %#v", direction, bad)
			}
		}
	}
	r := routes.Route{Method: "GET", Path: "/sample", Target: "notes#index", PathStyle: routes.GoSegment, Extensions: []string{"xml", "rss"}}
	if r.Portable() {
		t.Fatal("accepted a format list on a Go path")
	}
	r.PathStyle, r.Extension = routes.RailsFormat, "xml"
	if r.Portable() {
		t.Fatal("accepted both format constraint fields")
	}
}
