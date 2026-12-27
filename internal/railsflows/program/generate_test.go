package program

import (
	"bytes"
	"testing"
)

func TestGenerateUsesOnlyTheDeclaredOperations(t *testing.T) {
	report := Report{Flows: []Flow{{
		Bindings: []Binding{{"GET", "/notes", "notes#index"}},
		Source:   "action",
		Hooks:    []Hook{{Key: "action", Kind: "around"}, {Key: "result", Kind: "finish"}},
		Steps:    []Step{{Op: "finish", Key: "result"}},
	}}}
	files, err := report.Generate()
	if err != nil || len(files) != 1 || !bytes.Contains(files["flows.go"], []byte("func Bind(")) ||
		bytes.Contains(files["flows.go"], []byte("/parts/")) {
		t.Fatal(err, string(files["flows.go"]))
	}
	f := &report.Flows[0]
	f.Hooks = append(f.Hooks, Hook{Key: "unreachable", Kind: "run"})
	if _, err := report.Generate(); err == nil {
		t.Fatal("accepted an unreachable operation")
	}
	f.Hooks = f.Hooks[:2]
	f.Steps[0].Op = "run"
	if _, err := report.Generate(); err == nil {
		t.Fatal("bound the wrong kind of hook")
	}
	f.Steps[0].Op = "finish"
	f.Bindings = append(f.Bindings, f.Bindings[0])
	if _, err := report.Generate(); err == nil {
		t.Fatal("accepted a duplicate binding")
	}
}
