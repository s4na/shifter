package inspection

import (
	"slices"
	"testing"

	"github.com/s4na/shifter/internal/native"
)

func TestNonHTTPFailureIsUnassigned(t *testing.T) {
	root := input(t, map[string]string{"api.go": goAPI, "extra.go": "package sample\nfunc spare() { go spare() }\nfunc other() { go spare() }\n"})
	r, _ := inspect(t, "to-rails", root)
	if r.Result != "generated" || r.NoSkipped() || r.Declarations == nil || len(r.Declarations.Skipped) != 2 {
		t.Fatalf("wrong HTTP scope: %+v", r)
	}
	in := native.Input{Target: "to-rails", Root: root, AllFunctions: true}
	r, err := InspectInput(in)
	if err != nil || r.Result != "blocked" || !r.AllFunctions || r.NoSkipped() || r.GeneratedFiles != 0 ||
		r.MethodsChecked != 4 || len(r.Blocked) > 0 || !slices.Equal(r.Pending, []int{1}) {
		t.Fatalf("lost non-HTTP failure: %v %+v", err, r)
	}
	var lines []int
	for _, p := range r.Problems {
		if p.Stage == "method" {
			if len(p.Routes) > 0 || p.File != 2 || p.Reason != "unsupported statement" {
				t.Fatalf("assigned non-HTTP failure: %+v", p)
			}
			lines = append(lines, p.Line)
		}
	}
	if !slices.Equal(lines, []int{2, 3}) {
		t.Fatalf("missing unregistered failures: %+v", r.Problems)
	}
}

func TestGoScopeRequiresEvidence(t *testing.T) {
	root := input(t, map[string]string{"api.go": goAPI})
	r, _ := inspect(t, "to-rails", root)
	if !r.NoSkipped() {
		t.Fatalf("missing Go inventory: %+v", r)
	}
	d := *r.Declarations
	for i := range 4 {
		next := d
		r.Declarations = &next
		switch i {
		case 0:
			r.Declarations = nil
		case 1:
			next.Complete = false
		case 2:
			next.Skipped = nil
		case 3:
			next.Functions, next.Methods = 0, 0
		}
		if r.NoSkipped() {
			t.Fatalf("accepted incomplete Go scope: %d", i)
		}
	}
}
