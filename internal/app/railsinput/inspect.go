// Package railsinput matches Rails routes with controller actions, models and filters.
package railsinput

import (
	"errors"
	"fmt"
	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/records"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/source"
	"io/fs"
	"os"
)

func Inspect(root string, registered routes.Report) (endpoint.Report, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return endpoint.Report{}, err
	}
	defer dir.Close()
	in := inputs{Routes: registered}
	const schema = "db/schema.rb"
	if src, err := source.OptionalFile(dir, schema); err != nil {
		return endpoint.Report{}, err
	} else if src != nil {
		in.Records, err = records.Rails(src)
		if err != nil {
			return endpoint.Report{}, err
		}
	}
	if info, err := dir.Lstat("app/models"); err == nil && info.IsDir() {
		in.Queries, err = queries.Rails(root)
		if err != nil {
			return endpoint.Report{}, err
		}
	} else if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return endpoint.Report{}, fmt.Errorf("expected a directory at app/models")
	}
	for _, r := range in.Routes.Routes {
		if r.Method == "POST" || r.Method == "PUT" || r.Method == "PATCH" || r.Method == "DELETE" {
			_, oneErr := dir.Lstat("controller.rb")
			_, manyErr := dir.Lstat("app/controllers")
			if errors.Is(oneErr, fs.ErrNotExist) && errors.Is(manyErr, fs.ErrNotExist) {
				break
			}
			in.Params, err = params.Rails(root)
			if err != nil {
				return endpoint.Report{}, err
			}
			break
		}
	}
	in.Templates, err = templates(root, dir)
	if err != nil {
		return endpoint.Report{}, err
	}
	report, err := readActions(root, in)
	if err != nil {
		return endpoint.Report{}, err
	}
	report.Issues = append(report.Issues, in.Routes.Issues...)
	for _, issue := range in.Records.Issues {
		report.Issues = append(report.Issues, routes.Issue{File: schema, Line: issue.Line, Reason: issue.Reason})
	}
	for _, issue := range in.Queries.Issues {
		report.Issues = append(report.Issues, routes.Issue{File: issue.File, Line: issue.Line, Reason: issue.Reason})
	}

	return report, nil
}
