package app

import (
	"encoding/json"
	"fmt"
	"maps"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/goserver"
	"github.com/s4na/shifter/internal/app/railsserver"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/router"
)

// The generated application uses literal bindings and statements. The plan
// is for inspection only and is never read by the server.
func Generate(direction string, p Plan, partial bool) (map[string][]byte, error) {
	return generate(direction, p, ProjectOptions{Partial: partial}, false)
}

// ProjectOptions controls incomplete routes and available project libraries.
type ProjectOptions struct {
	Partial      bool
	FlowBindings bool
}

// ProjectServer emits a server intended for editing. It can expose the
// unimplemented registrations for explicit binding in a partial project.
func ProjectServer(direction string, p Plan, options ProjectOptions) (map[string][]byte, error) {
	return generate(direction, p, options, true)
}

func generate(direction string, p Plan, config ProjectOptions, project bool) (map[string][]byte, error) {
	partial := config.Partial
	if len(p.Endpoints) == 0 && !(project && partial) {
		return nil, fmt.Errorf("処理全体を変換できるルートがありません")
	}
	if len(p.Issues) > 0 && !partial {
		return nil, fmt.Errorf("要確認の箇所が %d 件あります。出力先を省略して内容を確認してください", len(p.Issues))
	}
	bindings, err := bind(p, partial, project)
	if err != nil {
		return nil, err
	}
	output, err := router.Generate(direction, routes.Report{Production: p.Production, Routes: bindings}, false)
	if err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(document{appFormat, direction, p}, "", "  ")
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	if !project {
		files["shifter.json"] = append(data, '\n')
	}
	options := endpoint.RenderOptions{
		GoOrigin:     p.Origin == "go",
		Manual:       project && len(p.Routes) > len(p.Endpoints),
		FlowBindings: config.FlowBindings,
	}
	var server map[string][]byte
	switch direction {
	case "to-go":
		files["shifted/router.go"] = output["router.go"]
		files["shifted/routes.json"] = output["routes.json"]
		server, err = goserver.Render(p.Endpoints, options)
	case "to-rails":
		files["config/routes.rb"] = output["config/routes.rb"]
		files["routes.json"] = output["routes.json"]
		server, err = railsserver.Render(p.Endpoints, options)
	default:
		return nil, fmt.Errorf("unsupported application target")
	}
	if err != nil {
		return nil, err
	}
	maps.Copy(files, server)
	if !project {
		seal(files, direction)
	}
	return files, nil
}

// Match the entire registration, including source position and defaults.
// Route target names must never be interpolated as executable identifiers.
func bind(p Plan, partial, project bool) ([]routes.Route, error) {
	key := func(r routes.Route) string { b, _ := json.Marshal(r); return string(b) }
	indices := map[string][]int{}
	for i, e := range p.Endpoints {
		if e.Kind == endpoint.GoJSONObject && p.Origin != "go" {
			return nil, fmt.Errorf("JSON struct requires a Go source")
		}
		if len(e.PathChecks) > 0 && p.Origin != "go" {
			return nil, fmt.Errorf("path checks require a Go source")
		}
		if e.Kind == "exec" && p.Origin != "go" || e.Kind == "write" && p.Origin != "rails" {
			return nil, fmt.Errorf("write mapping does not match source language")
		}
		if err := e.Validate(); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", e.Route.File, e.Route.Line, err)
		}
		k := key(e.Route)
		indices[k] = append(indices[k], i)
	}
	out := make([]routes.Route, 0, len(p.Routes))
	for _, r := range p.Routes {
		k := key(r)
		if ids := indices[k]; len(ids) != 0 {
			r.Target = fmt.Sprintf("endpoint%d", ids[0])
			indices[k] = ids[1:]
		} else if partial && len(p.Issues) > 0 {
			if project {
				r.Target = "manual:" + r.Target
			} else {
				r.Target = "unsupported"
			}
		} else {
			return nil, fmt.Errorf("missing endpoint for route")
		}
		out = append(out, r)
	}
	for _, ids := range indices {
		if len(ids) > 0 {
			return nil, fmt.Errorf("endpoint without matching route")
		}
	}
	return out, nil
}
