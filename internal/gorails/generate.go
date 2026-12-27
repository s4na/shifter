// Package gorails builds a Rails API from a Go HTTP handler factory.
package gorails

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/s4na/shifter/internal/gorails/compiler"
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
	return generate(root, nil)
}

func GenerateModule(src *module.Module) (map[string][]byte, error) {
	return generate(src.Entry(), src)
}

func generate(root string, src *module.Module) (map[string][]byte, error) {
	entry, err := factory.Inspect(root)
	if err != nil {
		return nil, err
	}
	out, err := router.Generate("to-rails", entry.Report, false)
	if err != nil {
		return nil, err
	}
	code, err := compiler.CompileServer(entry.Files, entry.Setup, src, model.Key{Owner: entry.Owner, Name: entry.Name})
	if err != nil {
		return nil, err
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
	out["shifter-native.json"] = fmt.Appendf(nil, "{\"format\":\"shifter-native-v1\",\"target\":\"to-rails\",\"routes\":%d}\n", len(entry.Report.Routes))
	return out, nil
}
