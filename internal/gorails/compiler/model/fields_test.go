package model

import (
	"strings"
	"testing"
)

func TestFieldFollowsShortestEmbeddedPath(t *testing.T) {
	p := Parse(map[string]string{"fields.go": `package main
import "net/http"
type Base struct{ Value uint16; Link *Base }
type Layer struct{ *Base }
type Middle struct{ Layer; Value string }
type Outer struct{ Middle }
type Alias = Outer
type Direct struct{ Outer; Value bool }
type Cycle struct{ *Peer }
type Peer struct{ *Cycle; Marker byte }
func mount(){http.HandleFunc("GET /",nil)}`})
	for _, tc := range []struct{ owner, key, want string }{
		{"Layer", "Value", "uint16"},
		{"*Layer", "Base", "*Base"},
		{"Outer", "Value", "string"},
		{"*Alias", "Link", "*Base"},
		{"Direct", "Value", "bool"},
		{"Cycle", "Marker", "byte"},
		{"*Peer", "Missing", ""},
	} {
		p.Describe(strings.TrimPrefix(tc.owner, "*"))
		if got := p.Field(tc.owner, tc.key); got != tc.want {
			t.Errorf("%s.%s = %q, want %q", tc.owner, tc.key, got, tc.want)
		}
	}
}
