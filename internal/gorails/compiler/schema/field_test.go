package schema

import (
	"go/ast"
	"testing"
)

func TestSharedEmbeddingKeepsPathMultiplicity(t *testing.T) {
	types := Table{"Top": {}, "Left": {}, "Right": {}, "Shared": {}, "Leaf": {}}
	types["Top"].Add(nil, "Left", "")
	types["Top"].Add(nil, "Right", "")
	types["Left"].Add(nil, "Shared", "")
	types["Right"].Add(nil, "Shared", "")
	types["Shared"].Add(nil, "*Leaf", "")
	types["Leaf"].Add([]*ast.Ident{ast.NewIdent("ID")}, "int", "")
	if _, err := types.Field("Top", "ID"); err == nil {
		t.Fatal("two shortest paths to one field must be ambiguous")
	}
	types["Top"].Add(nil, "*Leaf", "")
	if got, err := types.Field("Top", "ID"); err != nil || got != "int" {
		t.Fatalf("shorter path should win: %q, %v", got, err)
	}
}

func TestCyclicAliasesAreRejected(t *testing.T) {
	types := Table{"A": {Alias: "B"}, "B": {Alias: "A"}}
	if _, err := types.Field("*A", "Missing"); err == nil {
		t.Fatal("cyclic alias accepted")
	}
}
