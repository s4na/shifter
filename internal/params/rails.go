// Package params translates individual Rails Strong Parameters filters.
package params

import (
	_ "embed"
	"fmt"
	"os"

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

// Rails reads controller source without requiring the application. Keep the
// Ruby process outside the input tree and discard project startup hooks.
func Rails(root string) (Report, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return Report{}, err
	}
	defer dir.Close()
	scan := ruby.Scan{Suffix: ".rb", Optional: true}
	files, err := scan.Read(dir, "app/controllers", "controller.rb")
	if err != nil {
		return Report{}, err
	}
	if len(files) == 0 {
		return Report{}, fmt.Errorf("expected Ruby sources in app/controllers or controller.rb")
	}
	return ruby.Parse[Report]("Rails parameter analysis", parser, files)
}
