package gorails

import (
	"go/ast"
	"go/token"

	"github.com/s4na/shifter/internal/gorails/compiler/model"
	"github.com/s4na/shifter/internal/gorails/factory"
)

// Inventory counts named declarations in the selected Go package, including
// those omitted from the Ruby program. Complete means every declaration was
// accounted for, even if it was skipped.
type Inventory struct {
	Complete  bool      `json:"complete"`
	Functions int       `json:"functions"`
	Methods   int       `json:"methods"`
	Skipped   []Skipped `json:"skipped"`
}

// Skipped identifies a declaration by one-based file, line and byte column.
type Skipped struct {
	Kind   string `json:"kind"`
	File   int    `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

type declaration struct {
	key  model.Key
	site Skipped
}

// The source reader selects files in lexical order. Walk the original syntax
// in that order so formatting and //line directives cannot move a report site.
func declarations(entry factory.Entry) []declaration {
	var out []declaration
	for i, file := range entry.Original {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			at := entry.Positions.PositionFor(fn.Pos(), false)
			key := model.Key{Name: fn.Name.Name}
			site := Skipped{Kind: "function", File: i + 1, Line: at.Line, Column: at.Column}
			if fn.Recv != nil && len(fn.Recv.List) == 1 {
				key.Owner = model.Receiver(fn.Recv.List[0].Type)
				site.Kind = "method"
			}
			out = append(out, declaration{key, site})
		}
	}
	return out
}

// The linker's synthetic identifiers cannot be declared in Go source.
// Remove each original key once to catch missing, extra and duplicate entries.
func complete(selected []declaration, index map[model.Key]*ast.FuncDecl) bool {
	remaining := make(map[model.Key]bool, len(index))
	for key := range index {
		if token.IsIdentifier(key.Name) {
			remaining[key] = true
		}
	}
	for _, decl := range selected {
		if !remaining[decl.key] {
			return false
		}
		delete(remaining, decl.key)
	}
	return len(selected) != 0 && len(remaining) == 0
}

func summarize(selected []declaration, index map[model.Key]*ast.FuncDecl, keys []model.Key) *Inventory {
	registered := make(map[model.Key]bool, len(keys))
	for _, key := range keys {
		registered[key] = true
	}
	inventory := &Inventory{Complete: complete(selected, index), Skipped: []Skipped{}}
	for _, decl := range selected {
		if decl.key.Owner == "" {
			inventory.Functions++
		} else {
			inventory.Methods++
		}
		if !registered[decl.key] {
			inventory.Skipped = append(inventory.Skipped, decl.site)
		}
	}
	return inventory
}
