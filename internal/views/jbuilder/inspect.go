// Package jbuilder compiles static Rails templates into view programs.
// It analyzes source text only. The caller owns data access and authorization.
package jbuilder

import (
	_ "embed"
	"os"

	"github.com/s4na/shifter/internal/source/ruby"
	"github.com/s4na/shifter/internal/views"
	"github.com/s4na/shifter/internal/views/resolution"
)

//go:embed expression.rb
var expression string

//go:embed values.rb
var values string

//go:embed template.rb
var template string

// Inspect reads Jbuilder files under app/views, then resolves all partials.
func Inspect(root string) (views.Report, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return views.Report{}, err
	}
	defer dir.Close()
	files, err := (ruby.Scan{Suffix: ".jbuilder"}).Read(dir, "app/views")
	if err != nil {
		return views.Report{}, err
	}
	report, err := ruby.Parse[views.Report]("JSON view analysis", expression+"\n"+values+"\n"+template, files)
	if err != nil {
		return views.Report{}, err
	}
	resolution.Resolve(&report)
	return report, nil
}
