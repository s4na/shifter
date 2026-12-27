// Package railsinput matches Rails routes with controller actions, models and filters.
package railsinput

import (
	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/railsinput/catalog"
	"github.com/s4na/shifter/internal/routes"
)

func Inspect(root string, registered routes.Report) (endpoint.Report, error) {
	in, err := catalog.Collect(root, registered)
	if err != nil {
		return endpoint.Report{}, err
	}
	report, err := readActions(root, in)
	if err != nil {
		return endpoint.Report{}, err
	}
	report.Issues = append(report.Issues, in.Routes.Issues...)
	for _, issue := range in.Records.Issues {
		report.Issues = append(report.Issues, routes.Issue{File: catalog.Schema, Line: issue.Line, Reason: issue.Reason})
	}
	for _, issue := range in.Queries.Issues {
		report.Issues = append(report.Issues, routes.Issue{File: issue.File, Line: issue.Line, Reason: issue.Reason})
	}

	return report, nil
}
