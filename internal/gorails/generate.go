// Package gorails builds a Rails API from a Go HTTP handler factory.
package gorails

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/s4na/shifter/internal/gorails/compiler"
	"github.com/s4na/shifter/internal/gorails/compiler/diagnostic"
	"github.com/s4na/shifter/internal/gorails/compiler/model"
	"github.com/s4na/shifter/internal/gorails/factory"
	"github.com/s4na/shifter/internal/gorails/module"
	"github.com/s4na/shifter/internal/gorails/program"
	"github.com/s4na/shifter/internal/gorails/web"
	"github.com/s4na/shifter/internal/routes/router"
)

// Generate never executes the Go package. Every registered handler must
// belong to the same entry point that the generated application invokes.
func Generate(root string) (map[string][]byte, error) {
	out, _, err := Build(root, nil, false)
	return out, err
}

func GenerateModule(src *module.Module) (map[string][]byte, error) {
	out, _, err := Build(src.Entry(), src, false)
	return out, err
}

// Build generates the server and accounts for the same compilation's registrations.
// Additional roots supply Ruby functions without changing HTTP registrations.
func Build(root string, src *module.Module, allFunctions bool) (files map[string][]byte, inventory *Inventory, err error) {
	defer diagnostic.Catch(&err)
	entry, err := factory.Inspect(root)
	if err != nil {
		return nil, nil, err
	}
	out, err := router.Generate("to-rails", entry.Report, false)
	if err != nil {
		return nil, nil, err
	}
	selected := declarations(entry)
	roots := []model.Key{{Owner: entry.Owner, Name: entry.Name}}
	if allFunctions {
		for _, decl := range selected {
			if decl.key != roots[0] {
				roots = append(roots, decl.key)
			}
		}
	}
	p := model.ParseModule(entry.Files, src, roots...)
	code, registered := compiler.Emit(p, entry.Setup)
	coverage := summarize(selected, p.Functions, registered)
	var option string
	if allFunctions {
		if !coverage.Complete || len(coverage.Skipped) != 0 {
			return nil, nil, fmt.Errorf("incomplete Go function or method translation")
		}
		option = `,"all_functions":true`
	}
	maps.Copy(out, web.Files())
	var init strings.Builder
	for _, group := range append(program.Runtime(), map[string][]byte{"http.rb": out["lib/http.rb"], "rack.rb": out["lib/rack.rb"], "actions.rb": []byte(code)}) {
		for _, name := range slices.Sorted(maps.Keys(group)) {
			fmt.Fprintf(&init, "require_relative '%s'\n", name)
			out["lib/"+name] = group[name]
		}
	}
	// Factory names are identifiers, route patterns already passed the common
	// route grammar. Single quotes keep Ruby interpolation out of literals.
	fmt.Fprintf(&init, "\nclass ShiftedProgram\n  FACTORY = ['%s', '%s'].freeze\n  REGISTRATIONS = [\n", entry.Owner, entry.Name)
	for _, r := range entry.Report.Routes {
		fmt.Fprintf(&init, "    ['%s', '%s'],\n", r.Method, r.Path)
	}
	init.WriteString("  ].freeze\nend\n")
	out["lib/program.rb"] = []byte(init.String())
	out["shifter-native.json"] = fmt.Appendf(nil, "{\"format\":\"shifter-native-v1\",\"target\":\"to-rails\",\"routes\":%d%s}\n", len(entry.Report.Routes), option)
	return out, coverage, nil
}
