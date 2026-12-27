package endpoint

import (
	"fmt"
	"strings"

	"github.com/s4na/shifter/internal/queries"
)

// Validate checks the contract before either target writes executable source.
func (e Spec) Validate() error {
	if e.Status < 200 || e.Status > 599 || strings.ContainsAny(e.ContentType, "\r\n\x00") {
		return fmt.Errorf("invalid response")
	}
	if e.ParentTable != "" {
		if e.Kind != "list" || e.Route.Method != "GET" || !identifier.MatchString(e.ParentTable) ||
			len(e.Args) == 0 || e.Args[0].Kind != "rails_integer" || e.MissingStatus != 404 {
			return fmt.Errorf("invalid collection parent")
		}
		if _, ok := e.Missing.(map[string]any); !ok {
			return fmt.Errorf("expected missing parent response")
		}
	}
	if e.Kind != GoCalculation && e.Calculation != nil {
		return fmt.Errorf("unexpected calculation")
	}
	if e.Kind != GoJSONObject && e.JSONObject != nil {
		return fmt.Errorf("unexpected Go JSON object")
	}
	if e.Write != nil && e.Kind != "write" {
		return fmt.Errorf("unexpected write mapping")
	}
	if e.Exec != nil && e.Kind != "exec" {
		return fmt.Errorf("unexpected Exec mapping")
	}
	if err := e.validateChecks(); err != nil {
		return err
	}
	switch e.Kind {
	case "exec":
		return validateExec(e)
	case RailsRedirect:
		_, _, err := e.Redirect()
		return err
	case RailsHealth:
		return validateHealth(e)
	case "write":
		return validateWrite(e)
	case GoCalculation, GoJSONObject:
		return e.validateJSONObject()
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
			case "string", "rails_integer", "rails_boolean", GoInt64:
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

func (e Spec) validateJSONObject() error {
	if e.Kind == GoCalculation {
		if e.Route.Method != "GET" || len(e.PathChecks) != 1 {
			return fmt.Errorf("expected one checked integer on a GET route")
		}
		if _, err := e.Calculation.Expressions(false); err != nil {
			return err
		}
	} else if !e.JSONObject.Valid() {
		return fmt.Errorf("invalid Go JSON object")
	}
	if e.Status == 204 || e.Status == 205 || e.Status == 304 ||
		e.ContentType == "" || e.Body != nil || e.SQL != "" || len(e.Fields)+len(e.Args) != 0 ||
		e.Missing != nil || e.MissingStatus != 0 || e.Failure != nil || e.FailureStatus != 0 {
		return fmt.Errorf("invalid Go JSON object")
	}
	return nil
}
