package model

import (
	"strings"
	"testing"
)

func TestDescriptorsPreserveTagsAndNestedShapes(t *testing.T) {
	p := Parse(map[string]string{"local.go": `package main
import web "net/http"
type Meta struct{ Sound bool }
type Batch struct{
 Meta
 Local string ` + "`json:\"tone,omitempty\"`" + `
 detail []struct{Code int}
 cb web.HandlerFunc
}
func routes(){web.HandleFunc("GET /",nil)}`})
	p.Describe("Batch")
	got := p.Descriptors()
	for _, expected := range []string{
		`["Meta","Meta",nil,true]`,
		`["Local","string","tone,omitempty",false]`,
		`["detail","[]@struct0",nil,false]`,
		`["Code","int",nil,false]`,
		`["cb","http.HandlerFunc",nil,false]`,
	} {
		if !strings.Contains(got, expected) {
			t.Fatalf("missing %s in %s", expected, got)
		}
	}
}

func TestFunctionGraph(t *testing.T) {
	p := Parse(map[string]string{
		"a.go": `package main
import "net/http"
func main(){serve()}
func serve(){http.HandleFunc("GET /", run)}
func ignored(){}`,
		"b.go": `package main
import "net/http"
func run(w http.ResponseWriter,r *http.Request){var watch Clock;watch.Tick();_ = watch.ignored}
type Clock struct{ignored bool}
func (Clock) Tick(){}
`})
	got := p.Reachable()
	if len(got) != 3 || got[0].Name != "serve" || got[1].Name != "run" || got[2] != (Key{"Clock", "Tick"}) {
		t.Fatalf("reachability = %v", got)
	}
}

func TestUnknownTypeCannotSelectAdapter(t *testing.T) {
	p := Parse(map[string]string{"x.go": `package main
import ("net/http";"sql")
type Network struct { Pool *sql.DB }
func routes(){http.HandleFunc("GET /",nil)}`})
	p.Describe("Network")
	if got := p.Field("Network", "Pool"); got == "*sql.DB" {
		t.Fatal("untrusted package obtained the SQL adapter")
	}
}
