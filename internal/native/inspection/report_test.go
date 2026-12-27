package inspection

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/native"
)

func input(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	for name, text := range files {
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		got := map[string]string{}
		err := fs.WalkDir(os.DirFS(root), ".", func(name string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(filepath.Join(root, name))
			got[name] = string(data)
			return err
		})
		if err != nil || !maps.Equal(got, files) {
			t.Errorf("input changed or files emitted during audit: %v", err)
		}
	})
	return root
}

func inspect(t *testing.T, target, root string) (Report, string) {
	t.Helper()
	r, err := Inspect(target, root, false)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(data)), "spindle") || strings.Contains(string(data), root) {
		t.Fatal("report disclosed source details")
	}
	if r.Format != "shifter-native-audit-v1" || r.Target != target || r.Scope == "" || r.Problems == nil {
		t.Fatalf("incomplete report: %s", data)
	}
	return r, string(data)
}

const goAPI = `package sample
import "net/http"
func spindle(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }
func routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /spindles", spindle)
	return m
}`

func TestAuditMatchesStrictGeneration(t *testing.T) {
	for _, tc := range []struct {
		target, schema string
		files          map[string]string
	}{
		{"to-rails", "", map[string]string{"spindle.go": goAPI}},
		{"to-go", "generated", map[string]string{
			"config/routes.rb": `Rails.application.routes.draw do
  get "spindles", to: "spindles#index"
end`,
			"app/spindles.rb": `class SpindlesController < ActionController::API
  def index
    head :ok
  end
end`,
			"db/schema.rb": `ActiveRecord::Schema[8.1].define(version: 1) do
  create_table "spindles" do |t|
    t.string "spindle_name"
  end
end`,
		}},
	} {
		t.Run(tc.target, func(t *testing.T) {
			root := input(t, tc.files)
			files, err := native.Generate(tc.target, root, false)
			if err != nil {
				t.Fatal(err)
			}
			r, data := inspect(t, tc.target, root)
			if r.Result != "generated" || r.Routes != 1 || r.GeneratedFiles != len(files) ||
				r.Schema != tc.schema || len(r.Problems) != 0 || len(r.Blocked) != 0 || len(r.Pending) != 0 || len(r.Unchecked) != 0 {
				t.Fatal(data)
			}
		})
	}
}

func blocked(t *testing.T, target, root string, stages ...string) (Report, string) {
	t.Helper()
	r, data := inspect(t, target, root)
	if r.Result != "blocked" || r.GeneratedFiles != 0 {
		t.Fatal(data)
	}
	for _, stage := range stages {
		if !slices.ContainsFunc(r.Problems, func(p Problem) bool { return p.Stage == stage && p.Reason != "" }) {
			t.Errorf("missing %q diagnostic: %s", stage, data)
		}
	}
	return r, data
}

func checkLocation(t *testing.T, r Report, stage string, file, line, column int) {
	t.Helper()
	if !slices.ContainsFunc(r.Problems, func(p Problem) bool {
		return p.Stage == stage && p.File == file && p.Line == line && p.Column == column
	}) {
		t.Errorf("missing %s at %d:%d:%d in %+v", stage, file, line, column, r.Problems)
	}
}

func TestAuditIndependentRailsProblems(t *testing.T) {
	root := input(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  mount SpindleEngine => "/spindle"
  get "spindles", to: "spindles#index"
end`,
		"db/schema.rb":     `raise "spindle-schema"`,
		"app/a_spindle.rb": `class SpindleSyntax <`,
		"app/b_spindle.rb": `raise "spindle-startup"
class SpindlesController < ActionController::API
  def index
    spindle_missing
  end
  def other
    SpindleUnknown.fetch("spindle-literal")
  end
end`,
		"app/c_spindle.rb": `class SpindleHelper
  def build
    spindle_call
  end
end`,
	})
	r, first := blocked(t, "to-go", root, "routes", "schema", "syntax", "declaration", "method")
	if r.Schema != "blocked" || r.Routes != 1 || r.SourceFiles != 3 || r.MethodsChecked != 3 || r.Unchecked["syntax"] != 1 {
		t.Fatalf("unexpected coverage: %+v", r)
	}
	checkLocation(t, r, "declaration", 2, 1, 1)
	checkLocation(t, r, "method", 2, 4, 5)
	checkLocation(t, r, "method", 2, 7, 5)
	checkLocation(t, r, "method", 3, 3, 5)
	_, again := inspect(t, "to-go", root)
	if first != again {
		t.Fatalf("unstable report:\n%s\n%s", first, again)
	}
}

func TestAuditRailsBlockedAndUncheckedRoutes(t *testing.T) {
	root := input(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  get "spindles", to: "spindles#index"
  get "spindles/missing", to: "spindles#missing"
  get "spindles/broken", to: "spindles#broken"
  get "spindles/inherited", to: "spindle_children#index"
  get "spindles/static", to: ->(_) { [200, { "content-type" => "application/json" }, ["[]"]] }
end`,
		"app/spindle_children.rb": `class SpindleChildrenController < SpindleParent
end`,
		"app/spindles.rb": `class SpindlesController < ActionController::API
  def index
    head :ok
  end
  def broken
    spindle_missing
  end
end`,
	})
	r, data := blocked(t, "to-go", root, "parent", "method", "action")
	var routes struct {
		Blocked []int `json:"blocked_routes"`
		Pending []int `json:"unchecked_routes"`
	}
	if err := json.Unmarshal([]byte(data), &routes); err != nil {
		t.Fatal(err)
	}
	if r.Routes != 5 || r.Schema != "absent" || !slices.Equal(routes.Blocked, []int{2, 3}) ||
		!slices.Equal(routes.Pending, []int{4}) || r.Unchecked["actions"] != 1 {
		t.Fatalf("unexpected route coverage: %s", data)
	}
}

func TestAuditInvalidBodyDoesNotSuppressOtherFindings(t *testing.T) {
	root := input(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  get "things", to: "things#index"
end`,
		"app/things.rb": `class Other < ActiveJob::Base
  work
rescue StandardError
end
class ThingsController < ActionController::API
  def index
    missing
  end
end`,
	})
	r, _ := blocked(t, "to-go", root, "declaration", "method")
	if !slices.Equal(r.Blocked, []int{1}) || r.MethodsChecked != 1 {
		t.Fatalf("lost independent findings: %+v", r)
	}
}

func TestAuditSharedAction(t *testing.T) {
	root := input(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  get "one", to: "ones#index"
  get "two", to: "twos#index"
  get "three", to: "threes#index"
end`,
		"app/shared.rb": `module Shared
  extend ActiveSupport::Concern
  def index
    reply
  end
end
class OnesController < ActionController::API
  include Shared
  def reply
    head :ok
  end
end
class TwosController < ActionController::API
  include Shared
end
class ThreesController < TwosController
end`,
	})
	r, _ := blocked(t, "to-go", root, "method")
	if !slices.Equal(r.Blocked, []int{2, 3}) || len(r.Pending) > 0 {
		t.Fatalf("shared action failure attributed to wrong controller: %+v", r)
	}
}

func TestAuditGoInitializers(t *testing.T) {
	root := input(t, map[string]string{
		"b_spindle.go": goAPI + "\nfunc init() { panic(\"spindle\") }",
		"a_spindle.go": "package sample\n//line spindle.go:93\nfunc init() {}",
	})
	r, _ := blocked(t, "to-rails", root, "factory", "initialization")
	if r.Routes != 1 || r.SourceFiles != 2 || r.Unchecked["actions"] != 1 || !slices.Equal(r.Pending, []int{1}) {
		t.Fatalf("unexpected coverage: %+v", r)
	}
	checkLocation(t, r, "initialization", 1, 3, 1)
	checkLocation(t, r, "initialization", 2, 9, 1)
}

func TestAuditGoUntranslatableHandler(t *testing.T) {
	source := strings.Replace(goAPI, "w.WriteHeader(204)", "go w.WriteHeader(204)", 1)
	root := input(t, map[string]string{"spindle.go": source})
	r, _ := blocked(t, "to-rails", root, "generation", "method")
	if r.Routes != 1 || !slices.Equal(r.Blocked, []int{1}) || len(r.Pending) != 0 || r.MethodsChecked != 1 {
		t.Fatalf("expected the unsupported handler to block its route: %+v", r)
	}
	checkLocation(t, r, "method", 1, 3, 56)
}

func TestAuditMalformedInputs(t *testing.T) {
	t.Run("inflections", func(t *testing.T) {
		root := input(t, map[string]string{
			"config/routes.rb": `Rails.application.routes.draw do
  get "spindles", to: "spindles#index"
end`,
			"config/initializers/inflections.rb": `raise "spindle-inflections"`,
			"app/spindle.rb":                     `raise "spindle-startup"`,
		})
		r, _ := blocked(t, "to-go", root, "inflections", "bindings", "declaration")
		if r.Schema != "unchecked" || !slices.Equal(r.Pending, []int{1}) || len(r.Blocked) != 0 {
			t.Fatalf("unexpected checks without inflections: %+v", r)
		}
	})
	t.Run("Rails", func(t *testing.T) {
		root := input(t, map[string]string{
			"config/routes.rb": `Rails.application.routes.draw do`,
			"app/spindle.rb":   "\xff",
		})
		blocked(t, "to-go", root, "routes", "source")
	})
	t.Run("Go", func(t *testing.T) {
		root := input(t, map[string]string{"spindle.go": "package sample\nfunc spindle("})
		blocked(t, "to-rails", root, "source")
	})
}

func TestAuditBaseReadAndWriteShareAnAction(t *testing.T) {
	root := input(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  get "spindles", to: "spindles#index"
  post "spindles", to: "spindles#index"
end`,
		"app/spindles_controller.rb": `class SpindlesController < ActionController::Base
  def index
    render plain: "read"
  end
end`,
	})
	r, _ := inspect(t, "to-go", root)
	if r.Result != "blocked" || r.Routes != 2 || !slices.Equal(r.Blocked, []int{2}) || len(r.Pending) != 0 {
		t.Fatalf("expected only the unsafe method to be blocked: %+v", r)
	}
}

func TestAuditBrowserWriteWithUnresolvedConcern(t *testing.T) {
	root := input(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  get "spindles", to: "spindles#index"
  post "spindles", to: "spindles#create"
end`,
		"app/spindles_controller.rb": `class SpindlesController < ActionController::Base
  include Pending
end
module Pending
  extend ActiveSupport::Concern
  include MissingConcern
end`,
	})
	r, _ := blocked(t, "to-go", root, "action")
	if !slices.Equal(r.Blocked, []int{2}) || !slices.Equal(r.Pending, []int{1}) {
		t.Fatalf("expected blocked writes and unchecked reads: %+v", r)
	}
}

func TestAuditDistinguishesMissingViews(t *testing.T) {
	root := input(t, map[string]string{
		"config/routes.rb": `Rails.application.routes.draw do
  get "spindles", to: "spindles#index"
  get "other", to: "spindles#other"
end`,
		"app/spindles_controller.rb": `class SpindlesController < ActionController::Base
  def index; end
  def other; end
end`,
		"app/views/spindles/index.html.erb": "<p>ok</p>",
	})
	r, _ := blocked(t, "to-go", root, "action")
	if !slices.Equal(r.Blocked, []int{2}) || len(r.Pending) != 0 {
		t.Fatalf("expected only the missing view to block generation: %+v", r)
	}
}
