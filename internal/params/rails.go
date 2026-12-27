// Package params translates individual Rails Strong Parameters filters.
package params

import (
	_ "embed"

	"github.com/s4na/shifter/internal/railsparse"
)

type Report struct {
	Filters []Filter `json:"filters"`
	Issues  []Issue  `json:"issues"`
}

type Issue struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

type Filter struct {
	Name   string  `json:"name"`
	File   string  `json:"file"`
	Line   int     `json:"line"`
	Method string  `json:"method"`
	Mode   string  `json:"mode"`
	Root   string  `json:"root,omitempty"`
	Fields []Field `json:"fields"`
}

type Field struct {
	Key    string  `json:"key"`
	Kind   string  `json:"kind"`
	Fields []Field `json:"fields,omitempty"`
}

//go:embed rails.rb
var parser string

// Rails reads controller source without requiring the application.
func Rails(root string) (Report, error) {
	return railsparse.Controllers[Report](root, "Rails parameter analysis", parser)
}
