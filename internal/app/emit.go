package app

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/routes"
)

// The generated application uses literal bindings and statements. The plan
// is for inspection only and is never read by the server.
func Generate(direction string, p Plan, partial bool) (map[string][]byte, error) {
	if len(p.Endpoints) == 0 {
		return nil, fmt.Errorf("処理全体を変換できるルートがありません")
	}
	if len(p.Issues) > 0 && !partial {
		return nil, fmt.Errorf("要確認の箇所が %d 件あります。出力先を省略して内容を確認してください", len(p.Issues))
	}
	bindings, err := bind(p, partial)
	if err != nil {
		return nil, err
	}
	router, err := routes.Generate(direction, routes.Report{Routes: bindings}, false)
	if err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(document{appFormat, direction, p}, "", "  ")
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{"shifter.json": append(data, '\n')}
	switch direction {
	case "to-go":
		files["shifted/router.go"] = router["router.go"]
		files["shifted/routes.json"] = router["routes.json"]
		err = emitGo(p.Endpoints, files, p.Origin == "go")
	case "to-rails":
		files["config/routes.rb"] = router["config/routes.rb"]
		files["routes.json"] = router["routes.json"]
		err = emitRails(p.Endpoints, files, p.Origin == "go")
	default:
		return nil, fmt.Errorf("unsupported application target")
	}
	if err != nil {
		return nil, err
	}
	seal(files, direction)
	return files, nil
}

// Match the entire registration, including source position and defaults.
// Route target names must never be interpolated as executable identifiers.
func bind(p Plan, partial bool) ([]routes.Route, error) {
	key := func(r routes.Route) string { b, _ := json.Marshal(r); return string(b) }
	indices := map[string][]int{}
	for i, e := range p.Endpoints {
		if err := validate(e); err != nil {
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
			r.Target = "unsupported"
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

func validate(e Endpoint) error {
	if e.Status < 200 || e.Status > 599 || strings.ContainsAny(e.ContentType, "\r\n\x00") {
		return fmt.Errorf("invalid response")
	}
	if e.Write != nil && e.Kind != "write" {
		return fmt.Errorf("unexpected write mapping")
	}
	switch e.Kind {
	case "write":
		return validateWrite(e)
	case "json", "empty":
	case "text":
		if _, ok := e.Body.(string); !ok {
			return fmt.Errorf("expected text response")
		}
	case "list", "one":
		if !queries.SQLiteSelect(e.SQL, len(e.Args)) || len(e.Fields) == 0 {
			return fmt.Errorf("incomplete query")
		}
		keys := map[string]bool{}
		for _, part := range strings.Split(e.Route.Path, "/") {
			if strings.HasPrefix(part, ":") || strings.HasPrefix(part, "*") {
				keys[part[1:]] = true
			}
		}
		for _, arg := range e.Args {
			if !keys[arg.Name] {
				return fmt.Errorf("argument is not a path parameter")
			}
			switch arg.Kind {
			case "string", "rails_integer", "rails_boolean":
			default:
				return fmt.Errorf("unsupported parameter type")
			}
		}
		names := map[string]bool{}
		for _, field := range e.Fields {
			if field.Name == "" || names[field.Name] {
				return fmt.Errorf("invalid or duplicate JSON field")
			}
			names[field.Name] = true
			switch field.Kind {
			case "string", "integer", "boolean", "float":
			default:
				return fmt.Errorf("unsupported field type")
			}
		}
		if e.Kind == "one" && (e.MissingStatus < 200 || e.MissingStatus > 599) {
			return fmt.Errorf("expected missing row response")
		}
		if e.FailureStatus != 0 && (e.FailureStatus < 400 || e.FailureStatus > 599) {
			return fmt.Errorf("invalid database error status")
		}
	default:
		return fmt.Errorf("unsupported response kind")
	}
	return nil
}

func contentType(e Endpoint) string {
	if e.ContentType != "" {
		return e.ContentType
	}
	switch e.Kind {
	case "empty":
		return ""
	case "text":
		return "text/plain; charset=utf-8"
	default:
		return "application/json"
	}
}

func responseBytes(body any) string {
	// Generate has already checked that the complete plan is JSON encodable.
	data, _ := json.Marshal(body)
	return string(data)
}

// Go's json.Encoder appends a newline, while Rails serializes JSON without it.
func bodyJSON(data any, goOrigin bool) string {
	if goOrigin {
		return responseBytes(data) + "\n"
	}
	return responseBytes(data)
}

func errorJSON(status int, data any, goOrigin bool) string {
	if !goOrigin && data == nil && status != 200 {
		return ""
	}
	return bodyJSON(data, goOrigin)
}
