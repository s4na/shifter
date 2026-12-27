package registration

import (
	"go/ast"
	"slices"
	"testing"
)

func TestWalkBindsEachCallAndReportsIssuesInPlace(t *testing.T) {
	plan := analyze(t, `
var ready = add(m, "/first")
func add(r router, path string) bool {
    r.HandleFunc("GET " + path, page)
    return true
}
func install(dynamic string) {
    for _, path := range []string{"/orange", "/lime"} {
        add(m, path)
    }
    add(m, dynamic)
    m.HandleFunc("POST /last", page)
    if ready { add(m, "/hidden") }
}
`)
	want := []string{
		"GET /first", "GET /orange", "GET /lime",
		"dynamic route pattern", "POST /last",
		"registration in an unsupported control flow or expression",
	}
	// All traversal state belongs to one walk, including receiver identities.
	for range 2 {
		var got []string
		var router string
		plan.Walk(func(site Site) {
			handler, ok := site.Handler.(*ast.Ident)
			if !ok || handler.Name != "page" || !site.LocalMethod {
				t.Errorf("unexpected binding: %+v", site)
			}
			if site.Router == "" || router != "" && site.Router != router {
				t.Errorf("expected one router, got %q then %q", router, site.Router)
			}
			router = site.Router
			got = append(got, site.Pattern)
		}, func(_ ast.Node, reason string) {
			got = append(got, reason)
		})
		if !slices.Equal(got, want) {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}
