package discovery

import "testing"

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
