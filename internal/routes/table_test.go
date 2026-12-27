package routes

import (
	"reflect"
	"testing"
)

func TestGoTableSelectsOnlyNamedInitializer(t *testing.T) {
	dir := t.TempDir()
	goSource(t, dir, "types.go", `package api
type row struct { Method, Pattern, Endpoint, Action string }
type rules []row
const base = "/alerts/"
func install() { m.HandleFunc("GET /other", Other) }
func reset(guide rules) { guide[0].Pattern = "/" }`)
	goSource(t, dir, "api.go", `package api
import h "net/http"
var unused, guide = rules{{}}, rules{
  {Method: h.MethodPatch, Pattern: base+"~:name(.:format)", Endpoint: "alerts", Action: "mark"},
  row{Method: "HEAD", Pattern: base+"*rest", Endpoint: "headers"},
}`)
	report, err := GoTable(dir, "guide")
	want := Report{Routes: []Route{
		{Method: "PATCH", Path: "/alerts/~:name", Target: "alerts", Action: "mark", File: "api.go", Line: 4, PathStyle: railsFormat},
		{Method: "HEAD", Path: "/alerts/*rest", Target: "headers", File: "api.go", Line: 5, PathStyle: railsNoFormat},
	}, Issues: []Issue{}}
	if err != nil || !reflect.DeepEqual(report, want) {
		t.Fatalf("table: %v %+v", err, report)
	}
	ordinary, err := Inspect("to-rails", dir)
	if err != nil || len(ordinary.Issues) > 0 || len(ordinary.Routes) != 1 || ordinary.Routes[0].Path != "/other" {
		t.Fatalf("registration scan: %v %+v", err, ordinary)
	}
	for _, direction := range []string{"to-rails", "to-go"} {
		files, err := Generate(direction, report, false)
		if err != nil {
			t.Fatal(err)
		}
		reverse := map[string]string{"to-go": "to-rails", "to-rails": "to-go"}[direction]
		back, err := Inspect(reverse, saveRouter(t, files))
		if err != nil || !reflect.DeepEqual(back, want) {
			t.Fatalf("%s: %v %+v", direction, err, back)
		}
	}
}

func TestGoTableRequiresPackageVariable(t *testing.T) {
	dir := t.TempDir()
	goSource(t, dir, "app.go", `package api
type rule struct { Method, Path, Target string }
var values = []int{12}
var array = [1]rule{}
var alias = values
var dynamic = build()
var pointers = []*rule{}
var duplicate = []rule{}
var duplicate = []rule{}
func register() { local := []rule{}; _ = local }`)
	for _, name := range []string{"", "_", "var", "a.b", "values", "array", "alias", "dynamic", "pointers", "duplicate", "local", "absent"} {
		if _, err := GoTable(dir, name); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
}

func TestGoTableUnsupportedRows(t *testing.T) {
	dir := t.TempDir()
	goSource(t, dir, "app.go", `package api
type rule struct { Method, Path, Pattern, Target, Endpoint, Action, Guard string }
var rules = []rule{
  {Method: "GET", Path: "/", Target: "ok"},
  {Method: "GET", Path: "/a", Target: "one", Guard: "check"},
  {Method: "GET", Path: "/a", Pattern: "/b", Target: "two"},
  {Method: "GET", Path: "/a", Endpoint: "three", Target: "four"},
  {Method: "GET", Path: "/a", Target: build()},
  {Method: "GET", Path: "/a", Target: "five", Action: "x\ny"},
  {Method: "GET", Path: "/a"},
  {Method: "GET", Path: "/:key/:key", Target: "six"},
  {Method: "GET", Path: "/:format(.:format)", Target: "seven"},
  {Method: "GET", Path: "/~:action", Target: "eight"},
  {Method: "GET", Path: "/:controller", Target: "nine"},
  {Method: "GET", Path: "/:id-:name", Target: "ten"},
  {Method: "GET", Path: "/*first/:last", Target: "eleven"},
  {Method: "TRACE", Path: "/a", Target: "twelve"},
  {"GET", "/a", "", "thirteen", "", "", ""},
  makeRule(),
}`)
	report, err := GoTable(dir, "rules")
	if err != nil || len(report.Routes) != 1 || len(report.Issues) != 15 {
		t.Fatalf("%v %+v", err, report)
	}
	for i, issue := range report.Issues {
		if issue.File != "app.go" || issue.Line != i+5 || issue.Reason == "" {
			t.Error(issue)
		}
	}
}

func TestGoTableReportsDirectWrites(t *testing.T) {
	dir := t.TempDir()
	goSource(t, dir, "app.go", `package api
type rule struct { Method, Path, Target string; compiled int }
var rules = []rule{{Method: "GET", Path: "/cabin", Target: "read"}}
func init() {
  rules[0].compiled = 1
  rules[0].Target = "other"
  rules[0] = rule{}
  rules = append(rules, rule{})
  copy(rules, []rule{})
  clear(rules)
  copy(rules[1:], rules)
  _ = append(rules[:0], rule{})
}`)
	report, err := GoTable(dir, "rules")
	if err != nil || len(report.Routes) != 1 || len(report.Issues) != 7 {
		t.Fatalf("%v %+v", err, report)
	}
	for i, issue := range report.Issues {
		if issue.Line != 6+i {
			t.Error(issue)
		}
	}
}
