package endpoint

import (
	"testing"

	"github.com/s4na/shifter/internal/routes"
)

func TestExecRequiresExactlyOneKnownSourcePerArgument(t *testing.T) {
	for _, tc := range []struct {
		name  string
		arg   Binding
		valid bool
	}{
		{"title", Binding{Path: "key"}, true},
		{"title", Binding{Field: "title"}, true},
		{"title", Binding{}, false},
		{"title", Binding{Path: "key", Field: "title"}, false},
		{"title", Binding{Field: "key"}, false},
		{"title", Binding{Path: "title"}, false},
		{"title", Binding{Field: "TITLE"}, false},
		{"a\"\n", Binding{Field: "a\"\n"}, false},
	} {
		in := JSONInput{Fields: []Field{{Kind: "string", Name: tc.name}}, Failure: ErrorReply{Status: 400}}
		x := Exec{SQL: "DELETE FROM items WHERE title = ?", Bindings: []Binding{tc.arg}, Failure: ErrorReply{Status: 500}, Input: &in}
		e := Spec{Route: routes.Route{Method: "DELETE", Path: "/items/:key"}, Kind: "exec", Exec: &x, Status: 204}
		if err := e.Validate(); (err == nil) != tc.valid {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}
