package flows_test

import (
	"reflect"
	"testing"

	"github.com/s4na/shifter/internal/flows"
)

func TestSplitInputPreservesNestedBranch(t *testing.T) {
	branch := flows.Step{Op: "nil", Result: "err", Key: "a", Not: true, Then: []flows.Step{{Op: "finish", Key: "fail"}}}
	f := flows.Flow{
		Hooks: []flows.Hook{{Kind: "nil", Result: "err", Key: "a", End: "d"}, {Kind: "finish", Key: "fail"}},
		Steps: []flows.Step{{Op: "method", Value: "GET", Else: []flows.Step{branch}}},
	}
	if f.SplitInput("a", "b", "fail", "id") || f.SplitInput("missing", "b", "c", "id") {
		t.Fatal("split overlapping or absent hook")
	}
	if !f.SplitInput("a", "b", "c", "id") || f.SplitInput("a", "b", "c", "id") {
		t.Fatal(f)
	}
	branch.Key = "c"
	want := []flows.Step{{Op: "input", Key: "a", Result: "id"}, branch}
	if !reflect.DeepEqual(f.Steps[0].Else, want) || len(f.Hooks) != 3 ||
		f.Hooks[0] != (flows.Hook{Kind: "input", Key: "a", End: "b", Result: "id"}) ||
		f.Hooks[1] != (flows.Hook{Kind: "nil", Key: "c", End: "d", Result: "err"}) ||
		f.Hooks[2].Key != "fail" {
		t.Fatal(f)
	}
}
