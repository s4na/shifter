// Package params translates individual Rails Strong Parameters filters.
package params

import (
	_ "embed"

	"github.com/s4na/shifter/internal/railsparse"
	"github.com/s4na/shifter/internal/source/ruby"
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
	Column int     `json:"column,omitempty"`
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
	files, err := railsparse.Controllers(root)
	if err != nil {
		return Report{}, err
	}
	return InspectRails(files)
}

// InspectRails locates parameter filters in the supplied controller snapshot.
func InspectRails(files map[string]string) (Report, error) {
	return ruby.Parse[Report]("Rails parameter analysis", parser, files)
}
