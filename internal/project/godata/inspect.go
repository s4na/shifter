// Package godata joins partial handler plans with path inputs and an
// optional SQL package. It emits argument builders only when both the
// route input and the exact call to a reviewed statement are available.
package godata

import (
	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/layers/plan"
	"github.com/s4na/shifter/internal/pathinputs"
	"github.com/s4na/shifter/internal/routes/gohandler"
	"github.com/s4na/shifter/internal/sqlargs"
	"github.com/s4na/shifter/internal/sqllinks"
)

// Inspect refines the flows with isolated input steps before matching SQL hooks.
func Inspect(root, sqlRoot string, pkg *gohandler.Package, report *flows.Report, existing map[string]plan.Inspection) (map[string]plan.Inspection, error) {
	parts := map[string]plan.Inspection{}
	inputs := pathinputs.Extract(pkg, report.Flows)
	if len(inputs.Inputs) > 0 || len(inputs.Issues) > 0 {
		parts["path_inputs"] = plan.Inspection{
			Report: inputs,
			Count:  len(inputs.Inputs),
			Issues: len(inputs.Issues),
			Generate: func(bool) (map[string][]byte, error) {
				return pathinputs.Generate(inputs)
			},
		}
	}
	if sqlRoot != "" {
		links, err := sqllinks.Inspect(root, sqlRoot, pkg.GoPackage, report.Flows, existing, inputs.Inputs...)
		if err != nil {
			return nil, err
		}
		parts["sql_links"] = plan.Inspection{
			Report: links,
			Count:  len(links.Reads) + len(links.Records),
			Issues: len(links.Issues),
			Generate: func(bool) (map[string][]byte, error) {
				return sqllinks.Generate(links)
			},
		}
		arguments := sqlargs.Inspect(pkg.GoPackage, inputs.Inputs, links.Links)
		if len(arguments.Plans) > 0 {
			parts["sql_args"] = plan.Inspection{
				Report: arguments, Count: len(arguments.Plans),
				Generate: func(bool) (map[string][]byte, error) { return sqlargs.Generate(arguments) },
			}
		}
	}
	return parts, nil
}
