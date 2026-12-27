package endpoint

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/s4na/shifter/internal/params"
)

var identifier = regexp.MustCompile(`^[a-z_][a-z_0-9]*$`)

func validateWrite(e Spec) error {
	w := e.Write
	if w == nil || !identifier.MatchString(w.Table) || len(e.Fields) == 0 || e.SQL != "" || len(e.Args) > 0 {
		return fmt.Errorf("missing write mapping")
	}
	if w.Record && (e.Status < 200 || e.Status >= 300 || e.Status == 204 || e.Status == 205) || !w.Record && e.Status != 204 {
		return fmt.Errorf("expected record JSON or an empty 204")
	}
	method := e.Route.Method
	switch w.Action {
	case "create":
		if method != "POST" || w.PathKey != "" {
			return fmt.Errorf("expected POST")
		}
	case "update":
		if method != "PUT" && method != "PATCH" {
			return fmt.Errorf("expected PUT or PATCH")
		}
	case "destroy":
		if method != "DELETE" || w.Filter != nil || w.Record {
			return fmt.Errorf("expected DELETE")
		}
	default:
		return fmt.Errorf("unsupported write")
	}
	if w.Action != "create" && (!identifier.MatchString(w.PathKey) || !slices.Contains(strings.Split(e.Route.Path, "/"), ":"+w.PathKey)) {
		return fmt.Errorf("expected primary key from path")
	}
	columns := map[string]string{}
	for _, f := range e.Fields {
		if !identifier.MatchString(f.Name) || columns[f.Name] != "" {
			return fmt.Errorf("invalid column name")
		}
		switch f.Kind {
		case "string", "boolean", "integer", "float":
			columns[f.Name] = f.Kind
		default:
			return fmt.Errorf("unknown column type")
		}
	}
	if columns["id"] != "integer" || columns["type"] != "" || columns["lock_version"] != "" {
		return fmt.Errorf("expected plain integer primary key")
	}
	if w.RequiredStrings != nil {
		if !w.Record || len(w.RequiredStrings) == 0 || w.Action == "create" && e.Status != 201 || w.Action == "update" && e.Status != 200 {
			return fmt.Errorf("expected conditional record response")
		}
		seen := map[string]bool{}
		for _, name := range w.RequiredStrings {
			if columns[name] != "string" || seen[name] {
				return fmt.Errorf("expected distinct required text columns")
			}
			seen[name] = true
		}
	}
	if w.Action == "destroy" {
		return nil
	}
	if w.Filter == nil {
		return fmt.Errorf("expected an explicit attribute filter")
	}
	fields, root, err := Permitted(*w.Filter)
	if err != nil {
		return err
	}
	for part := range strings.SplitSeq(e.Route.Path, "/") {
		if strings.HasSuffix(part, ":"+root) || strings.HasSuffix(part, "*"+root) {
			return fmt.Errorf("ambiguous parameter root")
		}
	}
	for _, f := range fields {
		if f.Kind != "scalar" || f.Key == "id" || columns[f.Key] == "" {
			return fmt.Errorf("unexpected write attribute")
		}
	}
	return nil
}

func Permitted(f params.Filter) ([]params.Field, string, error) {
	switch f.Mode {
	case "require_permit":
		if identifier.MatchString(f.Root) && len(f.Fields) > 0 {
			return f.Fields, f.Root, nil
		}
	case "expect":
		if len(f.Fields) == 1 && f.Fields[0].Kind == "object" && identifier.MatchString(f.Fields[0].Key) && len(f.Fields[0].Fields) > 0 {
			return f.Fields[0].Fields, f.Fields[0].Key, nil
		}
	}
	return nil, "", fmt.Errorf("expected one required parameter object")
}
