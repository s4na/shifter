// Package compiler emits Go functions from statically parsed Rails API classes.
// No application code is loaded or passed to an interpreter for execution.
package compiler

import (
	_ "embed"
	"errors"
	"go/format"
	"unicode/utf8"

	"github.com/s4na/shifter/internal/native/compiler/controllers"
	"github.com/s4na/shifter/internal/native/compiler/emitter"
	"github.com/s4na/shifter/internal/source/ruby"
)

//go:embed declarations.rb
var declarations string

//go:embed compile.rb
var compiler string

// Reader defines the production compiler for generation and offline diagnostics.
func Reader() string {
	return ruby.InflectionsReader() + "\n" + emitter.Source() + "\n" + declarations + "\n" + controllers.Source() + "\n" + compiler + "\n"
}

//go:embed run.rb
var run string

// Compile emits declarations without requiring specific HTTP bindings.
func Compile(files map[string]string) (string, error) {
	return CompileRoutes(files, nil)
}

// CompileRoutes also checks each controller#action against its expected
// controller class. The result belongs in the generated server's main package.
func CompileRoutes(files map[string]string, actions map[string]string) (string, error) {
	return CompileWithInflections(files, actions, "")
}

func CompileWithInflections(files map[string]string, actions map[string]string, rules string) (string, error) {
	return CompileHTTP(files, actions, rules, nil)
}

// CompileHTTP passes all HTTP methods for each binding. The check cannot
// infer read-only requests from action names.
func CompileHTTP(files, actions map[string]string, rules string, methods map[string][]string) (string, error) {
	out, err := CompileViews(files, actions, rules, methods, nil)
	return out.Source, err
}

// Output identifies precisely the implicit responses selected by the compiler.
type Output struct {
	Source string
	Views  []string
}

// CompileViews checks each template's application layout against the controller lineage.
func CompileViews(files, actions map[string]string, rules string, methods map[string][]string, layouts map[string]bool) (Output, error) {
	for _, source := range files {
		if !utf8.ValidString(source) {
			return Output{}, errors.New("invalid Ruby source encoding")
		}
	}
	reader := Reader() + run
	result, err := ruby.Parse[Output]("Rails API compilation", reader, []any{files, actions, rules, methods, layouts})
	if err != nil {
		return Output{}, err
	}
	code, err := format.Source([]byte(result.Source))
	if err != nil {
		return Output{}, errors.New("invalid generated Rails API functions")
	}
	result.Source = string(code)
	return result, nil
}
