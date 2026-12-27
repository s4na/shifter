package registration

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"testing"
)

func analyze(t *testing.T, source string) *Plan {
	t.Helper()
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, "web.go", `package web
type router struct{}
func (router) HandleFunc(pattern string, f func()) {}
var m router
func page() {}
`+source, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	info := types.Info{
		Defs:  map[*ast.Ident]types.Object{},
		Uses:  map[*ast.Ident]types.Object{},
		Types: map[ast.Expr]types.TypeAndValue{},
	}
	files := []*ast.File{file}
	var config types.Config
	if _, err := config.Check("web", set, files, &info); err != nil {
		t.Fatal(err)
	}
	return Analyze(files, &info)
}

func names(funcs []*ast.FuncDecl) []string {
	var result []string
	for _, fn := range funcs {
		result = append(result, fn.Name.Name)
	}
	return result
}

func TestInitializerOrderAndIndependentRoots(t *testing.T) {
	plan := analyze(t, `
var ready = outer(inner())
func inner() int { m.HandleFunc("GET /first", page); return 1 }
func outer(n int) bool { extra(); return true }
func extra() { m.HandleFunc("GET /second", page) }
func install() { add[string]() }
func add[T any]() { m.HandleFunc("GET /third", page) }
func separate() { m.HandleFunc("GET /fourth", page) }
`)
	if len(plan.diagnostics) != 0 {
		t.Fatal(plan.diagnostics)
	}
	var calls []string
	for _, call := range plan.initializers {
		fn := plan.helper(call)
		if fn == nil || !plan.reaches(call) || !plan.resolved(call) {
			t.Fatal("unresolved initializer helper")
		}
		calls = append(calls, fn.Name.Name)
	}
	if !slices.Equal(calls, []string{"inner", "outer"}) {
		t.Error(calls)
	}
	if got := names(plan.roots); !slices.Equal(got, []string{"install", "separate"}) {
		t.Error(got)
	}
	if got := names(plan.candidates); !slices.Equal(got, []string{"inner", "outer", "extra", "install", "add", "separate"}) {
		t.Error(got)
	}
}

func TestIndirectCallsAndCyclesAreNotRoots(t *testing.T) {
	plan := analyze(t, `
var ready = func() bool { direct(); return true }()
var disabled = false && conditional()
var deferred = stored
func direct() { m.HandleFunc("GET /start", page) }
func stored() { m.HandleFunc("GET /later", page) }
func conditional() bool { m.HandleFunc("GET /maybe", page); return true }
func left() { right() }
func right() { left(); m.HandleFunc("GET /loop", page) }
`)
	if len(plan.initializers) != 1 || len(plan.roots) != 0 || len(plan.diagnostics) != 2 {
		t.Fatalf("initializers %d, roots %v, diagnostics %v", len(plan.initializers), names(plan.roots), plan.diagnostics)
	}
	if got := names(plan.candidates); !slices.Equal(got, []string{"direct", "left", "right"}) {
		t.Error(got)
	}
	for _, d := range plan.diagnostics {
		if d.Reason != "indirect reference to registration helper" {
			t.Error(d)
		}
	}
}

func TestWritesDistinguishBindingsAndFields(t *testing.T) {
	plan := analyze(t, `
var server struct{ mux router }
func update(m router) { m = router{}; server.mux = m }
func install() { m.HandleFunc("GET /feed", page) }
`)
	if len(plan.writes) != 1 || !plan.fieldWrites["mux"] {
		t.Fatal(plan.writes, plan.fieldWrites)
	}
	for obj := range plan.writes {
		if obj.Name() != "m" || obj.Parent() == obj.Pkg().Scope() {
			t.Error("write to local binding marked package receiver")
		}
	}
}
