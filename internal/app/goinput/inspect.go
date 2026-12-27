// Package goinput binds HTTP registrations to statically verified Go handlers.
package goinput

import (
	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/routes"
)

func Inspect(root string, registered routes.Report) (endpoint.Report, error) {
	selects, err := queries.Go(root)
	if err != nil {
		return endpoint.Report{}, err
	}
	report, err := readHandlers(root, registered.Routes, selects.Queries)
	if err != nil {
		return endpoint.Report{}, err
	}
	report.Issues = append(report.Issues, registered.Issues...)
	for _, issue := range selects.Issues {
		report.Issues = append(report.Issues, routes.Issue{File: issue.File, Line: issue.Line, Reason: issue.Reason})
	}

	return report, nil
}
