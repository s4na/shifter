package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/records"
	"github.com/s4na/shifter/internal/routes"
)

// Plan retains even the known routes whose handlers could not be converted.
// Omitting one could silently direct its requests to a more general handler.
type Plan struct {
	endpoint.Report
	Origin string         `json:"origin"`
	Routes []routes.Route `json:"routes"`
}

func Inspect(direction, root string) (Plan, error) {
	if direction != "to-go" && direction != "to-rails" {
		return Plan{}, fmt.Errorf("expected to-go or to-rails")
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return Plan{}, err
	}
	defer dir.Close()
	if result, ok, err := generated(dir, direction); ok || err != nil {
		return result, err
	}
	r, err := routes.Inspect(direction, root)
	if err != nil {
		return Plan{}, err
	}
	in := Inputs{Routes: r}
	if direction == "to-rails" {
		in.Queries, err = queries.Go(root)
		if err != nil {
			return Plan{}, err
		}
		report, err := fromGo(root, in)
		if err != nil {
			return Plan{}, err
		}
		return assemble(in, report, "go", "")
	}
	const schema = "db/schema.rb"
	if src, err := optionalFile(dir, schema); err != nil {
		return Plan{}, err
	} else if src != nil {
		in.Records, err = records.Rails(src)
		if err != nil {
			return Plan{}, err
		}
	}
	if info, err := dir.Lstat("app/models"); err == nil && info.IsDir() {
		in.Queries, err = queries.Rails(root)
		if err != nil {
			return Plan{}, err
		}
	} else if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return Plan{}, fmt.Errorf("expected a directory at app/models")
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
				return Plan{}, err
			}
			break
		}
	}
	report, err := fromRails(root, in)
	if err != nil {
		return Plan{}, err
	}
	return assemble(in, report, "rails", schema)
}

func optionalFile(dir *os.Root, name string) ([]byte, error) {
	info, err := dir.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular file: %s", name)
	}
	return dir.ReadFile(name)
}

func assemble(in Inputs, r endpoint.Report, origin, schema string) (Plan, error) {
	p := Plan{Report: r, Origin: origin, Routes: in.Routes.Routes}
	p.Issues = append(p.Issues, in.Routes.Issues...)
	for _, issue := range in.Records.Issues {
		p.Issues = append(p.Issues, routes.Issue{File: schema, Line: issue.Line, Reason: issue.Reason})
	}
	for _, issue := range in.Queries.Issues {
		p.Issues = append(p.Issues, routes.Issue{File: issue.File, Line: issue.Line, Reason: issue.Reason})
	}
	if p.Issues == nil {
		p.Issues = []routes.Issue{}
	}
	if p.Endpoints == nil {
		p.Endpoints = []endpoint.Spec{}
	}
	if len(p.Endpoints) != len(p.Routes) && len(p.Issues) == 0 {
		return Plan{}, fmt.Errorf("missing handler diagnostics")
	}
	return p, nil
}
