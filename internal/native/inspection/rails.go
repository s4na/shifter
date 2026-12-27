package inspection

import (
	_ "embed"
	"os"

	"github.com/s4na/shifter/internal/native"
	"github.com/s4na/shifter/internal/native/compiler"
	"github.com/s4na/shifter/internal/native/endpoints"
	"github.com/s4na/shifter/internal/routes/discovery"
	"github.com/s4na/shifter/internal/routes/router"
	"github.com/s4na/shifter/internal/source/ruby"
)

//go:embed impact.rb
var impact string

//go:embed reader.rb
var reader string

type findings struct {
	Framework      FrameworkScope
	Pending        []int
	Files, Types   int
	MethodsChecked int `json:"methods_checked"`
	Blocked        []int
	Unchecked      map[string]int
	Problems       []Problem
}

func inspectDeclarations(files native.RailsSource, actions [][3]*string, rules string, layouts map[string]bool, scopeOnly bool) (findings, error) {
	return ruby.Parse[findings]("diagnostics", compiler.Reader()+impact+"\n"+reader, []any{files, actions, rules, layouts, scopeOnly})
}

// A successful HTTP compilation can still exclude entire framework classes.
func (r *Report) inspectSkipped(files native.RailsSource) {
	report, err := inspectDeclarations(files, nil, "", nil, true)
	if err != nil {
		r.problem("inspection", "unable to check skipped classes")
		return
	}
	r.Framework = &report.Framework
}

func (r *Report) rails(dir *os.Root, files native.RailsSource) {
	rules, err := ruby.Inflections(dir)
	if err == nil && rules != "" {
		_, err = ruby.Parse[bool]("inflections", ruby.InflectionsReader()+"\nrequire \"json\"\nStaticInflections.read(JSON.parse(STDIN.read)); puts JSON.generate(true)", rules)
	}
	invalidRules := err != nil
	if invalidRules {
		rules = ""
		r.problem("inflections", "unreadable or unsupported initializer")
		r.Schema = "unchecked"
	} else {
		r.schema(native.CompileSchema(dir, rules))
	}
	actions := [][3]*string{}
	var layouts map[string]bool
	reg, err := discovery.RailsWithInflections(dir, r.Production, rules)
	if err != nil {
		r.problem("routes", "could not read route declarations")
	} else {
		r.Routes = len(reg.Routes)
		for _, issue := range reg.Issues {
			r.Problems = append(r.Problems, Problem{Stage: "routes", Line: issue.Line, Reason: "unsupported declaration"})
		}
		if _, err := router.Generate("to-go", reg.Report, false); err != nil {
			r.problem("router", "router cannot be generated")
		}
		catalog, err := endpoints.Resolve(dir, reg, rules)
		if err != nil || invalidRules {
			r.problem("bindings", "could not resolve route bindings")
		} else {
			layouts = catalog.Layouts
			for _, route := range reg.Routes {
				var pair [3]*string
				if owner, ok := catalog.Owners[route.Target]; ok {
					pair = [3]*string{&route.Target, &owner, &route.Method}
				}
				actions = append(actions, pair)
			}
		}
	}
	if files == nil {
		r.problem("source", "could not read Ruby files")
		r.pendingRoutes()
		return
	}
	report, err := inspectDeclarations(files, actions, rules, layouts, false)
	if err != nil {
		r.problem("inspection", "unable to check Ruby declarations")
		r.pendingRoutes()
		return
	}
	r.Framework = &report.Framework
	r.SourceFiles, r.Types, r.MethodsChecked = report.Files, report.Types, report.MethodsChecked
	r.Blocked, r.Pending, r.Unchecked = report.Blocked, report.Pending, report.Unchecked
	r.Problems = append(r.Problems, report.Problems...)
	if len(actions) == 0 {
		r.pendingRoutes()
	}
}
