// Package app assembles inspected endpoints into runnable applications.
package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/goinput"
	"github.com/s4na/shifter/internal/app/railsinput"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/router"
)

// Plan retains even the known routes whose handlers could not be converted.
// Omitting one could silently direct its requests to a more general handler.
type Plan struct {
	endpoint.Report
	Origin     string            `json:"origin"`
	Routes     []routes.Route    `json:"routes"`
	NamedPaths map[string]string `json:"-"`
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
	if _, err := dir.Lstat("shifter-project.json"); !errors.Is(err, fs.ErrNotExist) {
		return Plan{}, fmt.Errorf("cannot reverse an editable Shifter project")
	}
	if result, ok, err := generated(dir, direction); ok || err != nil {
		return result, err
	}
	r, err := router.InspectRegistry(direction, root)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{Routes: r.Routes, NamedPaths: r.NamedPaths}
	if direction == "to-rails" {
		p.Origin = "go"
		p.Report, err = goinput.Inspect(root, r.Report)
	} else {
		p.Origin = "rails"
		p.Report, err = railsinput.Inspect(root, r.Report)
	}
	if err != nil {
		return Plan{}, err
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
