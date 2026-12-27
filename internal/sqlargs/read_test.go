package sqlargs

import (
	"testing"

	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/pathinputs"
	"github.com/s4na/shifter/internal/sqllinks"
)

func TestReadRequiresOneMatchingOperationAndReadyInputs(t *testing.T) {
	r := sqllinks.Read{Binding: flows.Binding{"GET", "/sample/:area", "item"}, Hook: "h", Query: "find", Type: "record", Types: []string{"int64"}}
	p := Plan{Binding: r.Binding, Hook: r.Hook, Name: r.Query, Layer: "queries", Slots: []Slot{{Position: 1, Parameter: 2, Path: "id", Integer: true}}}
	paths := map[string]pathinputs.Input{"id": {Binding: r.Binding, Hook: "h", Key: "id", Integer: true, Ready: true}}
	match := func(plan Plan, reads ...sqllinks.Read) *Read {
		return indexReads(sqllinks.Report{Records: reads}).match(plan, paths)
	}
	if match(p, r) == nil || match(p, r, r) != nil || match(p) != nil {
		t.Fatal("ambiguous operation")
	}
	for _, edit := range []func(*sqllinks.Read){
		func(v *sqllinks.Read) { v.Binding[1] = "/other/:area" },
		func(v *sqllinks.Read) { v.Hook = "other" },
		func(v *sqllinks.Read) { v.Query = "other" },
		func(v *sqllinks.Read) { v.Types = []string{"string"} },
		func(v *sqllinks.Read) { v.Types = nil },
	} {
		unrelated := r
		edit(&unrelated)
		if match(p, unrelated) != nil {
			t.Fatal(unrelated)
		}
	}
	q := p
	q.Layer = "mutations"
	if match(q, r) != nil {
		t.Fatal("matched write")
	}
	paths["id"] = pathinputs.Input{Binding: r.Binding, Hook: "other", Key: "id", Integer: true}
	if match(p, r) != nil {
		t.Fatal("matched unready local")
	}
	p.Slots[0].Inline = true
	if match(p, r) != nil {
		t.Fatal("matched unrelated inline expression")
	}
}
