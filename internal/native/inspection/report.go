// Package inspection explains blockers without emitting or running a server.
// Diagnostic passes never change the production compiler's decision.
package inspection

import (
	"encoding/json"
	"errors"
	"os"

	"github.com/s4na/shifter/internal/native"
)

type Problem struct {
	Stage           string `json:"stage"`
	File            int    `json:"file,omitempty"`
	Line            int    `json:"line,omitempty"`
	Column          int    `json:"column,omitempty"`
	Reason          string `json:"reason"`
	Routes          []int  `json:"routes,omitempty"`
	CandidateRoutes []int  `json:"candidate_routes,omitempty"`
}

type SkippedClass struct {
	Kind    string `json:"kind"`
	File    int    `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Methods int    `json:"methods"`
}

// FrameworkScope covers four Rails base classes outside the native HTTP
// server. A missing or incomplete index must never pass a strict scope check.
type FrameworkScope struct {
	Complete bool           `json:"complete"`
	Skipped  []SkippedClass `json:"skipped"`
}

func (r Report) NoSkippedClasses() bool {
	return r.Framework != nil && r.Framework.Complete && r.Framework.Skipped != nil && len(r.Framework.Skipped) == 0
}

// NoSkipped requires a complete inventory for the selected direction.
// An empty or missing Go program cannot describe a generated server.
func (r Report) NoSkipped() bool {
	if r.Target == "to-go" {
		return r.NoSkippedClasses()
	}
	d := r.Declarations
	return r.Target == "to-rails" && d != nil && d.Complete &&
		d.Functions+d.Methods > 0 && d.Skipped != nil && len(d.Skipped) == 0
}

type Report struct {
	Format           string              `json:"format"`
	Target           string              `json:"target"`
	Production       bool                `json:"production,omitempty"`
	Result           string              `json:"result"`
	Routes           int                 `json:"routes"`
	GeneratedFiles   int                 `json:"generated_files"`
	AllFunctions     bool                `json:"all_functions,omitempty"`
	Declarations     *native.GoInventory `json:"declarations,omitempty"`
	Framework        *FrameworkScope     `json:"framework,omitempty"`
	Schema           string              `json:"schema,omitempty"`
	SourceFiles      int                 `json:"source_files,omitempty"`
	Types            int                 `json:"types,omitempty"`
	MethodsChecked   int                 `json:"methods_checked,omitempty"`
	HelpersChecked   int                 `json:"helpers_checked,omitempty"`
	DependencyIssues int                 `json:"dependency_issues,omitempty"`
	Blocked          []int               `json:"blocked_routes,omitempty"`
	Pending          []int               `json:"unchecked_routes,omitempty"`
	Unchecked        map[string]int      `json:"unchecked,omitempty"`
	Problems         []Problem           `json:"problems"`
	Scope            string              `json:"scope"`
}

func (r *Report) problem(stage, reason string) {
	r.Problems = append(r.Problems, Problem{Stage: stage, Reason: reason})
}

// When a prerequisite fails, never let an empty list of findings look like
// a completed check of the dependent handlers.
func (r *Report) pendingRoutes() {
	if r.Routes == 0 {
		return
	}
	r.Pending = make([]int, r.Routes)
	for i := range r.Pending {
		r.Pending[i] = i + 1
	}
	if r.Unchecked == nil {
		r.Unchecked = map[string]int{}
	}
	r.Unchecked["actions"] = r.Routes
}

// Inspect always tries strict generation first, in memory. Diagnostics after
// failure may be incomplete, even when they find no more source problems.
func Inspect(target, root string, production bool) (Report, error) {
	in, err := native.Open(target, root, production, "")
	if err != nil {
		return Report{}, err
	}
	return InspectInput(in)
}

func InspectInput(in native.Input) (Report, error) {
	target, root, production := in.Target, in.Root, in.Production
	r := Report{Format: "shifter-native-audit-v1", Target: target, Production: production, AllFunctions: in.AllFunctions, Result: "blocked", Problems: []Problem{},
		Scope: "Static generation only. Findings after a failed attempt are partial. Builds, tests and runtime behavior are unverified."}
	if target != "to-go" && target != "to-rails" || production && target != "to-go" || in.AllFunctions && target != "to-rails" {
		return r, errors.New("invalid audit target or source option")
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return r, errors.New("could not open the source directory")
	}
	defer dir.Close()
	var files map[string][]byte
	var source native.RailsSource
	if target == "to-go" {
		r.Framework = &FrameworkScope{}
		source, err = native.ReadRails(dir)
		if err == nil {
			files, err = source.Generate(dir, production)
		}
	} else {
		files, r.Declarations, err = in.GenerateRails()
	}
	if err == nil {
		var manifest struct{ Routes int }
		if json.Unmarshal(files["shifter-native.json"], &manifest) != nil || manifest.Routes == 0 {
			return r, errors.New("incomplete native manifest")
		}
		r.Result = "generated"
		r.GeneratedFiles = len(files)
		r.Routes = manifest.Routes
		if target == "to-go" {
			r.schema(files["schema.sql"], nil)
			r.inspectSkipped(source)
		}
		return r, nil
	}
	if target == "to-go" {
		r.rails(dir, source)
	} else {
		r.goServer(in)
	}
	if len(r.Problems) == 0 {
		r.problem("generation", "strict compilation failed")
	}
	return r, nil
}

func (r *Report) schema(ddl []byte, err error) {
	switch {
	case err != nil:
		r.Schema = "blocked"
		r.problem("schema", "unsupported or unreadable schema")
	case len(ddl) > 0:
		r.Schema = "generated"
	default:
		r.Schema = "absent"
	}
}
