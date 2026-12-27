// Package project combines a server plan with reusable, independently reviewed
// libraries. A translated query never implies that a handler was translated.
package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/s4na/shifter/internal/app"

	"github.com/s4na/shifter/internal/layers"
	"github.com/s4na/shifter/internal/layers/storage"
	"github.com/s4na/shifter/internal/project/goparts"
	"github.com/s4na/shifter/internal/project/railsparts"

	"github.com/s4na/shifter/internal/source"
	"github.com/s4na/shifter/internal/views"
)

type Options struct {
	Production bool
	Direction  string
	Root       string
	// Go applications can keep SQL operations and the schema outside the HTTP package.
	SQLRoot, Schema, Table string
}

type Component struct {
	Converted int `json:"converted"`
	Issues    int `json:"issues"`
	Report    any `json:"report"`
}

type Project struct {
	Target      string               `json:"target"`
	Application app.Plan             `json:"application"`
	Parts       map[string]Component `json:"parts"`
	generators  map[string]layers.Inspection
}

func Inspect(opts Options) (*Project, error) {
	if opts.Direction != "to-rails" && opts.Direction != "to-go" {
		return nil, fmt.Errorf("expected to-go or to-rails")
	}
	if opts.Direction == "to-go" && (opts.SQLRoot != "" || opts.Schema != "" || opts.Table != "") {
		return nil, fmt.Errorf("--sql-root, --schema and --table require a Go input")
	}
	p := &Project{Target: opts.Direction, Parts: map[string]Component{}, generators: map[string]layers.Inspection{}}
	var err error
	if opts.Production && opts.Direction != "to-go" {
		return nil, fmt.Errorf("--production requires Rails input")
	}
	if opts.Table != "" {
		p.Application, err = app.InspectTable(opts.Root, opts.Table)
	} else {
		p.Application, err = app.InspectSource(opts.Direction, opts.Root, opts.Production)
	}
	if err != nil {
		return nil, err
	}
	if opts.Direction == "to-rails" {
		err = p.goParts(opts)
	} else {
		err = p.railsParts(opts.Root)
	}
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (p *Project) add(name, path string) error {
	part, err := layers.Inspect(name, p.Target, path, "", false)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	p.include(name, part)
	return nil
}

func (p *Project) include(name string, part layers.Inspection) {
	p.Parts[name] = Component{Converted: part.Count, Issues: part.Issues, Report: part.Report}
	p.generators[name] = part
}

func (p *Project) goParts(opts Options) error {
	root := opts.SQLRoot
	if root == "" {
		root = opts.Root
	}
	for _, name := range []string{"queries", "mutations"} {
		if err := p.add(name, root); err != nil {
			return err
		}
	}
	// Fully translated servers already include each response. Route tables
	// alone do not identify the Go handler that sends a response.
	if opts.Table == "" && len(p.Application.Issues) > 0 {
		parts, err := goparts.Handlers(opts.Root, p.Application, opts.SQLRoot, p.generators)
		if err != nil {
			return err
		}
		for name, part := range parts {
			p.include(name, part)
		}
	}
	if opts.Schema != "" {
		return p.add("records", opts.Schema)
	}
	return nil
}

func (p *Project) railsParts(root string) error {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close()
	exists := func(path string) bool { _, err := dir.Lstat(path); return !errors.Is(err, fs.ErrNotExist) }
	if exists("app/views") {
		if err := p.add("views", root); err != nil {
			return err
		}
	}
	if exists("controller.rb") || exists("app/controllers") {
		templates, _ := p.Parts["views"].Report.(views.Report)
		parts, err := railsparts.Handlers(root, p.Application, templates.Names())
		if err != nil {
			return err
		}
		for name, part := range parts {
			p.include(name, part)
		}
	}
	models := exists("app/models")
	if models {
		if err := p.add("queries", root); err != nil {
			return err
		}
	}
	schema, err := source.OptionalFile(dir, "db/schema.rb")
	if err != nil || schema == nil {
		return err
	}
	part, err := storage.Records(p.Target, schema)
	if err != nil {
		return err
	}
	p.include("records", part)
	if models {
		return p.add("associations", root)
	}
	return nil
}
