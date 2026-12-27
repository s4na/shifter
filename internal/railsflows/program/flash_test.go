package program

import "testing"

func TestFlashHookMustBelongToTheRedirect(t *testing.T) {
	r := Report{Flows: []Flow{{
		Bindings: []Binding{{"GET", "/visit", "notes#visit"}},
		Source:   "action",
		Hooks:    []Hook{{Key: "action", Kind: "around"}, {Key: "dest", Kind: "origin"}, {Key: "save", Kind: "flash"}},
		Steps:    []Step{{Op: "reply", Key: "dest", Flash: "save", Reply: "dest"}},
	}}}
	if _, err := r.Generate(); err != nil {
		t.Fatal(err)
	}
	f := &r.Flows[0]
	f.Hooks[1].Kind = "head_format"
	if _, err := r.Generate(); err == nil {
		t.Fatal("accepted flash on head")
	}
	f.Hooks[1].Kind = "origin"
	f.Steps[0].Flash = "missing"
	if _, err := r.Generate(); err == nil {
		t.Fatal("accepted an absent flash hook")
	}
}
